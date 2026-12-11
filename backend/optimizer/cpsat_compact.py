"""Compact mandatory-course CP-SAT model used by preview optimization.

One optional interval per patient/procedure/day, since same-day repetition is
forbidden. Starts are on the configured grid; this is deliberately conservative
versus the Go validator's off-grid contiguous-chain exception.
"""
from __future__ import annotations

import json
import os
import sys
import time
from collections import defaultdict
from datetime import date, datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_course import clock, overlaps, workdays, STAMP


def segment_date_budget_cap():
    """Maximum accepted solver budget; the request deadline remains authoritative."""
    return 120


def released_neighborhood_series(plans, procedures, hint_keys, neighborhood):
    """Return complete patient/procedure series whose dates may change.

    Keep this separate from time-grid hint validation: invalid incumbent
    times must still fail the regular fully-representable-hint guard.
    """
    placed = defaultdict(int)
    for n, pid, d in hint_keys:
        placed[n, pid] += 1
    missing_series = {(p["patientNumber"], pid) for p in plans
                      for pid in p["procedureIds"]
                      if placed[p["patientNumber"], pid] < p["procedureCounts"][pid]}
    if neighborhood in ("near-full-patient", "near-full-linked", "near-full-room"):
        missing_patients = {n for n, _ in missing_series}
        # Release all dates for the deficient patients. In the broader
        # neighborhood also release series using any of their rooms.
        rooms = {procedures[pid].get("room", "").strip().casefold()
                 for p in plans if p["patientNumber"] in missing_patients
                 for pid in p["procedureIds"]} - {""}
        if neighborhood == "near-full-room":
            rooms = {procedures[pid].get("room", "").strip().casefold()
                     for _, pid in missing_series} - {""}
        released = set()
        for p in plans:
            n = p["patientNumber"]
            ids = {pid for pid in p["procedureIds"] if n in missing_patients or
                   (neighborhood in ("near-full-linked", "near-full-room") and
                    procedures[pid].get("room", "").strip().casefold() in rooms)}
            links = {k: [v] for k,v in (p.get("procedurePrerequisites") or {}).items()}
            links.update({k:v for k,v in (p.get("procedurePrerequisiteAlternatives") or {}).items() if v})
            while True:
                enlarged = ids | {pid for target, prep in links.items()
                                  if ids & {target, *prep} for pid in (target, *prep)}
                if enlarged == ids:
                    break
                ids = enlarged
            released.update((n,pid) for pid in ids)
        return released
    if neighborhood == "room-target":
        target_rooms = {r.strip().casefold() for r in
                        json.loads(os.environ["CLINIC_CP_SEARCH_TARGET_ROOMS"])}
        if not target_rooms:
            raise ValueError("room-target requires selected rooms")
        released = set()
        linked_patients = {n for n, pid in missing_series
                           if procedures[pid].get("room", "").strip().casefold() in target_rooms}
        linked_search = os.environ.get("CLINIC_CP_SEARCH_LINKED_SEARCH") == "1"
        for p in plans:
            n = p["patientNumber"]
            ids = {pid for pid in p["procedureIds"]
                   if procedures[pid].get("room", "").strip().casefold() in target_rooms}
            if linked_search and n in linked_patients:
                ids.update(p["procedureIds"])
            links = {k: [v] for k, v in (p.get("procedurePrerequisites") or {}).items()}
            links.update({k: v for k, v in
                          (p.get("procedurePrerequisiteAlternatives") or {}).items() if v})
            changed = True
            while changed:
                changed = False
                for target, prep in links.items():
                    group = {target, *prep}
                    if group & ids and not group <= ids:
                        ids |= group
                        changed = True
            released.update((n, pid) for pid in ids)
        return released
    missing_patients = {n for n, pid in missing_series}
    missing_rooms = {procedures[pid].get("room", "").strip().casefold()
                     for n, pid in missing_series} - {""}
    return {(p["patientNumber"], pid) for p in plans for pid in p["procedureIds"]
            if (p["patientNumber"], pid) in missing_series
            or procedures[pid].get("room", "").strip().casefold() in missing_rooms
            or (neighborhood == "patient-dates" and p["patientNumber"] in missing_patients)}


def add_full_room_cover(model, plans, procedures, entries, start_domains, time_unit):
    """Redundant exact-cover constraints only for a fully saturated room.

    Legal start domains are derived exclusively from input constraints.
    At full demand the room must cover every reachable time unit if the
    total prescribed duration equals the union of reachable cells.
    Keep all original interval and medical constraints as well.
    """
    demand = defaultdict(int)
    for plan in plans:
        for pid in plan["procedureIds"]:
            proc = procedures[pid]
            room = proc.get("room", "").strip().casefold()
            if room:
                demand[room] += plan["procedureCounts"][pid] * (
                    proc["durationMinutes"] + proc.get("preparationMinutes", 0)) // time_unit
    cells = defaultdict(set)
    keys = defaultdict(list)
    for key, entry in entries.items():
        room = procedures[key[1]].get("room", "").strip().casefold()
        if not room:
            continue
        keys[room].append(key)
        for start in start_domains[key]:
            cells[room].update((key[2], t) for t in range(start, start + entry[2]))
    covered = 0
    for room, room_keys in keys.items():
        if not cells[room] or len(cells[room]) != demand[room]:
            continue
        # Use a bounded-size encoding; the interval model is always retained.
        if sum(len(start_domains[k]) for k in room_keys) > 20000:
            continue
        cover = defaultdict(list)
        for key in room_keys:
            take, begin, duration, _, _ = entries[key]
            choices = []
            for at in sorted(start_domains[key]):
                v = model.new_bool_var(f"cover_{key[0]}_{key[1]}_{key[2]}_{at}")
                choices.append(v)
                model.add(begin == at).only_enforce_if(v)
                for t in range(at, at + duration):
                    cover[key[2], t].append(v)
            model.add(sum(choices) == take)
        for group in cover.values():
            model.add_exactly_one(group)
        covered += 1
    return covered


def solve(data: dict) -> dict:
    began = time.monotonic()
    start = date.fromisoformat(data["startDate"])
    plans = data["plans"]
    procedures = data["procedures"]
    existing = data.get("occupied") or []
    absences = data.get("absences") or {}
    course = data.get("courseKey") or data["startDate"]
    step = data.get("settings", {}).get("timeStepMinutes") or 10
    time_unit = int(os.environ.get("CLINIC_CP_TIME_UNIT_MINUTES", "1"))
    if not 1 <= time_unit <= step or step % time_unit:
        raise ValueError("CP-SAT time unit must divide the configured time step")
    if time_unit != 1 and os.environ.get("CLINIC_CP_SEARCH_DATE_TIME") == "1":
        raise ValueError("time-unit compression is supported by the compact model only")
    count = sum(p["procedureCounts"][pid] for p in plans for pid in p["procedureIds"])
    horizon = max((p.get("startOffset", 0) + p["stayDays"] for p in plans), default=0)
    if count > 3000 or horizon > 365 or not 1 <= step <= 120:
        raise ValueError("compact optimizer input exceeds course limits")
    if not count:
        return {"appointments": [], "scheduledCount": 0, "unscheduledCount": 0,
                "optimizerStatus": "OPTIMAL"}
    if any(procedures[pid].get("isOptional") for p in plans for pid in p["procedureIds"]):
        raise ValueError("only mandatory appointments may be optimized")
    neighborhood = os.environ.get("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
    day_quality = neighborhood == "quality-times" and os.environ.get("CLINIC_CP_SEARCH_DAY_QUALITY") == "1"
    segment_metadata_only = (os.environ.get("CLINIC_CP_SEARCH_SEGMENT_DATE_TIME") == "1"
                             and os.environ.get("CLINIC_CP_SEARCH_SEGMENT_REUSE") in ("1", "2"))
    exact_grid = (not neighborhood and os.environ.get("CLINIC_CP_SEARCH_FULL_ONLY") == "1"
                  and os.environ.get("CLINIC_CP_SEARCH_EXACT_GRID") == "1")
    sparse_frozen = (os.environ.get("CLINIC_CP_SEARCH_SPARSE_FROZEN") == "1"
                     and neighborhood in ("room-target", "room-fixed", "room-times", "patient-dates", "near-full-patient", "near-full-linked", "near-full-room"))
    sparse_quality = day_quality or (neighborhood == "quality-times"
                      and os.environ.get("CLINIC_CP_SEARCH_SPARSE_QUALITY") == "1")
    raw_hint_keys = {
        (row["patientNumber"], row["procedureId"],
         (datetime.fromisoformat(row["startAt"]).date() - start).days)
        for row in data.get("searchHint") or []
    } if sparse_frozen or sparse_quality else set()
    released = (released_neighborhood_series(plans, procedures, raw_hint_keys, neighborhood)
                if sparse_frozen else set())
    omitted_dates = 0
    model = cp_model.CpModel()
    week = workdays(data)
    days = [start + timedelta(days=i) for i in range(horizon)]
    by_day = defaultdict(list)
    fixed_days = defaultdict(list)
    for slot in existing:
        s = datetime.fromisoformat(slot["startAt"])
        e = datetime.fromisoformat(slot["endAt"])
        patient = slot.get("patientNumber")
        same_course = slot.get("sourcePlanDate", "") in ("", course)
        if patient is not None and same_course and slot.get("procedureId"):
            fixed_days[patient, slot["procedureId"]].append((s.date() - start).days)
        a = max(0, (s.date() - start).days)
        z = min(horizon - 1, (e.date() - start).days)
        for d in range(a, z + 1):
            lo = s.hour * 60 + s.minute if s.date() == days[d] else 0
            hi = e.hour * 60 + e.minute if e.date() == days[d] else 1440
            if lo < hi:
                by_day[d].append((slot, lo, hi, same_course))
    entries = {}
    start_domains = {}
    time_origins = {}
    patient_days = defaultdict(list)
    rooms = defaultdict(list)
    demand_constraints = []
    grid_patient_cells = defaultdict(list)
    grid_room_cells = defaultdict(list)
    grid_start_literals = {}
    grid_options = 0
    for plan in plans:
        n = plan["patientNumber"]
        offset = plan.get("startOffset", 0)
        for pid in plan["procedureIds"]:
            p = procedures[pid]
            required = plan["procedureCounts"][pid]
            duration = p["durationMinutes"] + p.get("preparationMinutes", 0)
            if duration % time_unit:
                raise ValueError("procedure duration is not divisible by the configured CP-SAT time unit")
            gap = max(1, p["minIntervalDays"])
            weekly = p.get("defaultWeeklyCount") or 7
            room = p.get("room", "").strip().casefold()
            fixed = fixed_days[n, pid]
            series = {}
            for d in range(offset, offset + plan["stayDays"]):
                # An unchanged series already has its prescribed date set.
                # The ordinary neighborhood fixes all other x variables to
                # zero; omit those variables and their optional intervals
                # before constructing the model. Room/time constraints on
                # the retained appointments remain fully enforced.
                if ((sparse_quality or (sparse_frozen and (n, pid) not in released))
                        and (n, pid, d) not in raw_hint_keys):
                    omitted_dates += 1
                    continue
                day = days[d]
                work = week[day.isoweekday()]
                if not work["open"] or absences.get(str(n), {}).get(day.isoformat(), False):
                    continue
                if any(abs(d - f) < gap for f in fixed):
                    continue
                lo, hi = clock(work["start"]), clock(work["end"])
                # For compressed time, use each day's work start as the zero
                # point. Grid starts then map exactly to integer time units,
                # even when the workday itself does not begin at midnight.
                origin = lo if time_unit > 1 else 0
                if d in time_origins and time_origins[d] != origin:
                    raise ValueError("inconsistent workday time origin")
                time_origins[d] = origin
                blocks = [(clock(b["start"]), clock(b["end"])) for b in work.get("breaks", []) or []]
                # Fixed same-patient sessions additionally constrain relaxing-first.
                for slot, a, z, same_course in by_day[d]:
                    same_patient = same_course and slot.get("patientNumber") == n
                    if slot.get("patientNumber") is None or same_patient or (room and room == slot.get("room", "").strip().casefold()):
                        blocks.append((a, z))
                    old = procedures.get(slot.get("procedureId"), {})
                    if same_patient and old and plan["severity"] == "high":
                        if p.get("isRelaxing") and not old.get("isRelaxing"):
                            hi = min(hi, a)
                        elif not p.get("isRelaxing") and old.get("isRelaxing"):
                            blocks.append((0, z))
                allowed_minutes = [t for t in range(lo, hi - duration + 1, step)
                                   if all(not overlaps(t, t + duration, b) for b in blocks)]
                allowed = [(t - origin) // time_unit for t in allowed_minutes]
                if not allowed:
                    continue
                key = (n, pid, d)
                if segment_metadata_only or day_quality:
                    # SegmentDateTime creates its own variables. Retain the
                    # common legal domains and clinical metadata, not an
                    # unused parallel interval model.
                    entries[key] = (None, None, duration // time_unit, None, bool(p.get("isRelaxing")))
                    start_domains[key] = set(allowed)
                    continue
                take = model.new_bool_var(f"x_{n}_{pid}_{d}")
                begin = model.new_int_var_from_domain(cp_model.Domain.from_values(allowed), f"t_{n}_{pid}_{d}")
                duration_units = duration // time_unit
                interval = None
                if exact_grid:
                    grid_options += len(allowed)
                    if grid_options > 120000:
                        raise ValueError("exact-grid start option limit exceeded")
                    literals = {}
                    for at in allowed:
                        v = model.new_bool_var(f"s_{n}_{pid}_{d}_{at}")
                        literals[at] = v
                        for tick in range(at, at + duration_units):
                            grid_patient_cells[n, d, tick].append(v)
                            if room:
                                grid_room_cells[room, d, tick].append(v)
                    grid_start_literals[key] = literals
                    model.add(sum(literals.values()) == take)
                    model.add(begin == sum(at * v for at, v in literals.items())).only_enforce_if(take)
                else:
                    interval = model.new_optional_fixed_size_interval_var(begin, duration_units, take, f"i_{n}_{pid}_{d}")
                entry = (take, begin, duration_units, interval, bool(p.get("isRelaxing")))
                entries[key] = entry
                start_domains[key] = set(allowed)
                patient_days[n, d].append(entry)
                if room:
                    rooms[room, d].append(entry)
                series[d] = take
            if segment_metadata_only or day_quality:
                continue
            model.add(sum(series.values()) <= required)
            demand_constraints.append((list(series.values()), required))
            for d in range(offset - 6, offset + plan["stayDays"]):
                relevant = [x for i, x in series.items() if d <= i < d + 7]
                if relevant:
                    model.add(sum(relevant) <= max(0, weekly - sum(d <= f < d + 7 for f in fixed)))
            if gap > 1:
                for d in series:
                    relevant = [x for i, x in series.items() if d <= i < d + gap]
                    if len(relevant) > 1:
                        model.add(sum(relevant) <= 1)

    if day_quality:
        from cpsat_day_quality import solve_day_quality
        budget = float(os.environ.get("CLINIC_CP_SECONDS", "2"))
        if not 0 < budget <= 60:
            raise ValueError("invalid day quality budget")
        return solve_day_quality(data, days, entries, start_domains, time_origins, time_unit, budget, began)

    grid_cover_rooms = 0
    if exact_grid:
        room_volume = defaultdict(int)
        room_cells = defaultdict(int)
        for plan in plans:
            for pid in plan["procedureIds"]:
                proc = procedures[pid]
                room = proc.get("room", "").strip().casefold()
                room_volume[room] += plan["procedureCounts"][pid] * (
                    proc["durationMinutes"] + proc.get("preparationMinutes", 0)) // time_unit
        for room, _, _ in grid_room_cells:
            room_cells[room] += 1
        saturated = {r for r, cells in room_cells.items() if cells == room_volume[r]}
        grid_cover_rooms = len(saturated)
        for group in grid_patient_cells.values():
            if len(group) > 1:
                model.add_at_most_one(group)
        for (room, _, _), group in grid_room_cells.items():
            if room in saturated:
                model.add_exactly_one(group)
            elif len(group) > 1:
                model.add_at_most_one(group)

    if os.environ.get("CLINIC_CP_SEARCH_SEGMENT_DATE_TIME") == "1":
        partial_max = os.environ.get("CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL") == "1"
        if neighborhood or (partial_max and
                (os.environ.get("CLINIC_CP_SEARCH_FULL_ONLY") == "1" or
                 os.environ.get("CLINIC_CP_SEARCH_MAX_ONLY") != "1")) or (
                not partial_max and os.environ.get("CLINIC_CP_SEARCH_FULL_ONLY") != "1"):
            raise ValueError("segment-date trial requires an unscoped full-only or explicit partial maximum search")
        from cpsat_segment_date_time import solve_segment_date_time
        budget = float(os.environ.get("CLINIC_CP_SECONDS", "10"))
        workers = int(os.environ.get("CLINIC_CP_WORKERS", "2"))
        if not 0 < budget <= segment_date_budget_cap() or not 1 <= workers <= 4:
            raise ValueError("invalid segment-date budget")
        return solve_segment_date_time(data, days, entries, start_domains, time_origins,
                                       time_unit, budget, workers, began)

    # Safe common work-window bound, including overlapping breaks only once.
    packing = os.environ.get("CLINIC_CP_SEARCH_PACKING") == "1"
    for is_room, resource_days in ((False, patient_days), (True, rooms)):
        for (resource, d), group in resource_days.items():
            work = week[days[d].isoweekday()]
            lo, hi = clock(work["start"]), clock(work["end"])
            blocked = [(clock(b["start"]), clock(b["end"])) for b in work.get("breaks", []) or []]
            capacity = sum(not any(a <= t < z for a, z in blocked) for t in range(lo, hi))
            if not exact_grid:
                model.add_no_overlap([entry[3] for entry in group])
            model.add(sum(e[0] * e[2] for e in group) <= capacity // time_unit)
            if packing:
                from cpsat_date_time import free_segments
                # Redundant necessary bounds. Every selected interval is
                # contained in one connected free segment of its resource.
                # For each duration threshold, at most floor(L/threshold)
                # such intervals fit in a segment of length L.
                extra = []
                for slot, a, z, same_course in by_day[d]:
                    matches = (slot.get("patientNumber") is None or
                        (is_room and slot.get("room", "").strip().casefold() == resource) or
                        (not is_room and same_course and slot.get("patientNumber") == resource))
                    if matches:
                        extra.append((a, z))
                lengths = [z-a for a,z in free_segments(lo, hi, blocked + extra)]
                model.add(sum(e[0] * e[2] for e in group) <= sum(length // time_unit for length in lengths))
                for threshold in sorted({e[2] for e in group}):
                    model.add(sum(e[0] for e in group if e[2] >= threshold)
                              <= sum((length // time_unit) // threshold for length in lengths))

    for plan in plans:
        if plan["severity"] != "high":
            continue
        n = plan["patientNumber"]
        choices = {k: [v] for k, v in (plan.get("procedurePrerequisites") or {}).items()}
        choices.update(plan.get("procedurePrerequisiteAlternatives") or {})
        for d in range(plan.get("startOffset", 0), plan.get("startOffset", 0) + plan["stayDays"]):
            group = patient_days[n, d]
            relax = [e for e in group if e[4]]
            normal = [e for e in group if not e[4]]
            for a in relax:
                for b in normal:
                    model.add(a[1] + a[2] <= b[1]).only_enforce_if([a[0], b[0]])
            used = defaultdict(list)
            for target, options in choices.items():
                target_entry = entries.get((n, target, d))
                if target_entry is None:
                    continue
                witnesses = []
                for prep in options:
                    e = entries.get((n, prep, d))
                    if e is None:
                        continue
                    w = model.new_bool_var(f"pair_{n}_{target}_{prep}_{d}")
                    model.add_implication(w, e[0])
                    model.add(e[1] + e[2] <= target_entry[1]).only_enforce_if(w)
                    witnesses.append(w)
                    used[prep].append(w)
                # Exactly one distinct newly scheduled preparation. Protected
                # pairs remain fixed; never reuse an old preparation.
                model.add(sum(witnesses) == target_entry[0])
            for witnesses in used.values():
                model.add(sum(witnesses) <= 1)

    active = [e[0] for e in entries.values()]
    daily_patterns = os.environ.get("CLINIC_CP_SEARCH_DAILY_PATTERNS") == "1"
    if daily_patterns:
        from cpsat_patient_bound import maximal_patterns, add_patterns
        # The time domains already exclude all immutable occupancy. A
        # maximal feasible subset of a patient's day is a redundant date
        # constraint, useful to the LP and SAT propagation. The interval
        # constraints still enforce actual synchronized room booking.
        by_patient_day = defaultdict(list)
        severity = {p["patientNumber"]: p["severity"] for p in plans}
        for key, entry in entries.items():
            by_patient_day[key[0], key[2]].append((key, entry))
        pattern_cache = {}
        for (n, d), group in by_patient_day.items():
            if len(group) < 2 or len(group) > 16:
                continue
            windows = []
            durations = []
            relax = 0
            for i, (key, entry) in enumerate(group):
                duration = entry[2]
                starts = sorted(start_domains[key])
                segments = []
                lo = previous = starts[0]
                for value in starts[1:]:
                    if value != previous + 1:
                        segments.append((lo, previous + duration))
                        lo = value
                    previous = value
                segments.append((lo, previous + duration))
                windows.append(tuple(segments))
                durations.append(duration)
                if severity[n] == "high" and entry[4]:
                    relax |= 1 << i
            cache_key = (tuple(windows), tuple(durations), relax)
            if cache_key not in pattern_cache:
                pattern_cache[cache_key] = maximal_patterns(*cache_key)
            patterns = pattern_cache[cache_key]
            if len(patterns) == 1 and patterns[0] == (1 << len(group)) - 1:
                continue
            add_patterns(model, [e[0] for _, e in group], patterns, f"{n}_{d}")
    # Independently computed room relaxation optima are safe upper bounds.
    # They do not select appointment times or replace the final Go audit.
    upper_count = count
    bound_shortage = 0
    bounds = []
    cached_caps = os.environ.get("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", "")
    if os.environ.get("CLINIC_CP_SEARCH_ROOM_BOUNDS") == "1":
        from cpsat_room_bound import room_bounds
        bounds = room_bounds(data)
    elif cached_caps:
        # The Go caller supplies these independently computed caps for the
        # current course. They are search cuts, never a proof from this solver.
        room_demand = defaultdict(int)
        for p in plans:
            for pid in p["procedureIds"]:
                room_demand[procedures[pid].get("room", "").strip().casefold()] += p["procedureCounts"][pid]
        seen = set()
        for name, cap in json.loads(cached_caps).items():
            room = name.strip().casefold()
            if not room or room in seen or room not in room_demand or type(cap) is not int or not 0 <= cap <= room_demand[room]:
                raise ValueError("invalid cached room cap")
            seen.add(room)
            bounds.append({"room": name, "maximum": cap, "provenShortage": room_demand[room] - cap})
    for bound in bounds:
        if bound["maximum"] is None or not bound["provenShortage"]:
            continue
        room = bound["room"].strip().casefold()
        room_active = [e[0] for (n, pid, d), e in entries.items()
                       if procedures[pid].get("room", "").strip().casefold() == room]
        model.add(sum(room_active) <= bound["maximum"])
        bound_shortage += bound["provenShortage"]
    upper_count = count - bound_shortage
    if bound_shortage:
        model.add(sum(active) <= upper_count)
    # Only small courses get a secondary daily-load objective in this trial.
    # Its weight is bounded so that one extra session always wins.
    spread = []
    if count <= 80:
        for (n, d), group in patient_days.items():
            load = model.new_int_var(0, len(group), f"load_{n}_{d}")
            model.add(load == sum(e[0] for e in group))
            square = model.new_int_var(0, len(group)**2, f"square_{n}_{d}")
            model.add_multiplication_equality(square, [load, load])
            spread.append(square)
    weight = 1 + sum(len(group)**2 for group in patient_days.values()) if spread else 1
    model.maximize(weight * sum(active) - sum(spread))
    budget = float(os.environ.get("CLINIC_CP_SECONDS", "10"))
    workers = int(os.environ.get("CLINIC_CP_WORKERS", "2"))
    if not 0 < budget <= 60 or not 1 <= workers <= 4:
        raise ValueError("invalid CP-SAT solver budget")
    if os.environ.get("CLINIC_CP_SEARCH_DATE_TIME") == "1":
        from cpsat_date_time import solve_date_time
        return solve_date_time(data, days, week, entries, start_domains, budget, workers)
    solver = cp_model.CpSolver()
    solver.parameters.num_search_workers = workers
    if os.environ.get("CLINIC_CP_SEARCH_FAST_PRESOLVE") == "1":
        # Experimental time-limited portfolio: spend fewer of the five
        # seconds on SAT presolve and probing, preserving the same CP model.
        solver.parameters.max_presolve_iterations = 1
        solver.parameters.cp_model_probing_level = 0
    if daily_patterns:
        solver.parameters.linearization_level = 2
    seed = int(os.environ.get("CLINIC_CP_SEARCH_SEED", "1"))
    if not 0 <= seed <= 2147483647:
        raise ValueError("invalid CP-SAT search seed")
    solver.parameters.random_seed = seed
    # Large courses: try exact demand first, reserving part of the shared
    # time budget for maximum-cardinality search if no full schedule is found.
    full_only = os.environ.get("CLINIC_CP_SEARCH_FULL_ONLY") == "1"
    max_only = os.environ.get("CLINIC_CP_SEARCH_MAX_ONLY") == "1"
    # Optional incumbent supplied by the caller is advisory only: the
    # grid-only model may exclude some valid Go appointments.
    hints = {}
    for row in data.get("searchHint") or []:
        stamp = datetime.fromisoformat(row["startAt"])
        key = (row["patientNumber"], row["procedureId"], (stamp.date() - start).days)
        minute = stamp.hour * 60 + stamp.minute
        if key in entries:
            relative = minute - time_origins[key[2]]
            if relative >= 0 and relative % time_unit == 0:
                value = relative // time_unit
                if value in start_domains[key]:
                    hints[key] = value
    hinted = bool(data.get("searchHint"))
    quality = neighborhood == "quality-times"
    frozen_dates, frozen_starts = 0, 0
    near_full_cover_rooms = 0
    if quality:
        # Fix the exact patient/procedure/day set, not just the total count.
        # This also fixes treatment duration and number of visit days.
        if not hinted or len(hints) != len(data["searchHint"]):
            raise ValueError("quality requires a fully representable incumbent")
        selected = defaultdict(list)
        for key, e in entries.items():
            model.add(e[0] == int(key in hints))
            frozen_dates += 1
            if key in hints:
                selected[key[0], key[2]].append((e, hints[key]))
        gaps = []
        max_time_units = (1440 + time_unit - 1) // time_unit
        for (n, d), items in selected.items():
            if len(items) < 2:
                continue
            first = model.new_int_var(0, max_time_units, f"quality_first_{n}_{d}")
            last = model.new_int_var(0, max_time_units, f"quality_last_{n}_{d}")
            model.add_min_equality(first, [e[1] for e, _ in items])
            model.add_max_equality(last, [e[1] + e[2] for e, _ in items])
            duration = sum(e[2] for e, _ in items)
            previous = max(m + e[2] for e, m in items) - min(m for _, m in items) - duration
            gap = model.new_int_var(0, max(0, previous), f"quality_gap_{n}_{d}")
            model.add(gap == last - first - duration)
            model.add_hint(first, min(m for _, m in items))
            model.add_hint(last, max(m + e[2] for e, m in items))
            model.add_hint(gap, previous)
            gaps.append(gap)
        model.minimize(sum(gaps))
        full_only = False
        max_only = True
    elif neighborhood:
        if neighborhood not in ("room-fixed", "room-times", "patient-dates", "room-target", "near-full-patient", "near-full-linked", "near-full-room"):
            raise ValueError("unknown neighborhood")
        # Never silently drop incumbent slots when freezing a neighborhood.
        # A valid Go schedule may use starts outside this model's grid.
        if not hinted or len(hints) != len(data["searchHint"]):
            raise ValueError("neighborhood requires a fully representable incumbent")
        # Every frozen date is held by the same series-level decision as in
        # the prefilter. Never release just one end of a prerequisite link.
        released = released_neighborhood_series(plans, procedures, hints, neighborhood)
        for key, e in entries.items():
            n, pid, d = key
            if (n, pid) not in released:
                model.add(e[0] == int(key in hints))
                frozen_dates += 1
                if neighborhood == "room-fixed" and key in hints:
                    model.add(e[1] == hints[key])
                    frozen_starts += 1
        # The neighborhood never needs to return a lower-cardinality result.
        # All original clinical constraints are still in force.
        # Optional restricted search: force the room neighborhood to
        # find one additional session instead of returning the same count.
        # The original incumbent remains exclusively owned by the Go caller.
        strict_improvement = (neighborhood == "room-target"
                              and os.environ.get("CLINIC_CP_SEARCH_STRICT_IMPROVE") == "1")
        model.add(sum(active) >= len(hints) + int(strict_improvement))
        if neighborhood.startswith("near-full-"):
            if os.environ.get("CLINIC_CP_SEARCH_NEAR_FULL_MAX") == "1":
                # A strictly larger partial incumbent is useful if full
                # feasibility is too hard. Do not assert full-room coverage
                # in this mode: demand equality is not enforced.
                model.add(sum(active) >= len(hints) + 1)
            else:
                # Full feasibility, not another comfort/cardinality objective.
                # The caller keeps its validated incumbent on failure.
                for series, required in demand_constraints:
                    model.add(sum(series) == required)
                model.clear_objective()
                if os.environ.get("CLINIC_CP_SEARCH_NEAR_FULL_COVER") == "1":
                    # Unlike the global hybrid, encode only the already sparse
                    # repair neighborhood. Equality is justified by full demand.
                    near_full_cover_rooms = add_full_room_cover(model, plans, procedures, entries, start_domains, time_unit)
            if os.environ.get("CLINIC_CP_SEARCH_NEAR_FULL_REPAIR_HINT") == "1":
                solver.parameters.repair_hint = True
                solver.parameters.hint_conflict_limit = 200
    if hinted:
        for key, e in entries.items():
            if (not exact_grid or key in hints) and (not neighborhood.startswith("near-full-") or key in hints or key[:2] not in released):
                model.add_hint(e[0], int(key in hints))
            if key in hints:
                model.add_hint(e[1], hints[key])
                if exact_grid:
                    model.add_hint(grid_start_literals[key][hints[key]], 1)
    full_model = None
    exact_cover_rooms = grid_cover_rooms + near_full_cover_rooms
    if full_only or (count > 80 and not hinted and not max_only and not bound_shortage):
        full_model = model if exact_grid else model.clone()
        full_model.clear_objective()
        for series, required in demand_constraints:
            full_model.add(sum(series) == required)
        if full_only and not exact_grid and not neighborhood and os.environ.get("CLINIC_CP_SEARCH_EXACT_COVER") == "1":
            exact_cover_rooms = add_full_room_cover(full_model, plans, procedures, entries, start_domains, time_unit)
    built = time.monotonic()
    full_found = False
    full_status = "NOT_RUN"
    if full_model is not None:
        solver.parameters.max_time_in_seconds = budget if full_only else budget * 0.6
        status = solver.solve(full_model)
        full_status = solver.status_name(status)
        full_found = status in (cp_model.OPTIMAL, cp_model.FEASIBLE)
    if not full_found and not full_only:
        # Hint an empty feasible partial solution, not a Go-generated schedule.
        if not hinted:
            for e in entries.values():
                model.add_hint(e[0], 0)
        solver.parameters.max_time_in_seconds = max(0.001, budget - (time.monotonic() - built))
        status = solver.solve(model)
    if status not in (cp_model.OPTIMAL, cp_model.FEASIBLE):
        raise RuntimeError(f"CP-SAT no incumbent: {solver.status_name(status)}")
    output = []
    for (n, pid, d), (take, begin, duration, _, _) in entries.items():
        if solver.value(take):
            start_minute = time_origins[d] + solver.value(begin) * time_unit
            a = datetime.combine(days[d], datetime.min.time()) + timedelta(minutes=start_minute)
            output.append({"patientNumber": n, "procedureId": pid, "startAt": a.strftime(STAMP),
                           "endAt": (a + timedelta(minutes=duration * time_unit)).strftime(STAMP)})
    output.sort(key=lambda r: (r["startAt"], r["patientNumber"], r["procedureId"]))
    return {"appointments": output, "scheduledCount": len(output), "unscheduledCount": count - len(output),
            "optimizerStatus": solver.status_name(status), "modelSeconds": built - began,
            "solveSeconds": time.monotonic() - built, "variables": len(model.proto.variables),
            "timeUnitMinutes": time_unit,
            "searchPhase": neighborhood or ("full" if full_found else "hinted-maximize" if hinted else "maximize"),
            "fullStatus": full_status, "hintPlaced": len(hints),
            "exactCoverRooms": exact_cover_rooms,
            "exactGridOptions": grid_options,
            "frozenDates": frozen_dates, "frozenStarts": frozen_starts,
            "sparseFrozen": sparse_frozen, "omittedDates": omitted_dates,
            "roomUpperCount": upper_count, "roomProvenShortage": bound_shortage,
            "bestObjectiveBound": count if full_found else solver.best_objective_bound}


def main():
    try:
        json.dump(solve(json.load(sys.stdin)), sys.stdout, ensure_ascii=False)
        sys.stdout.write("\n")
    except (ValueError, KeyError, TypeError, RuntimeError) as exc:
        print(f"optimizer error: {exc}", file=sys.stderr)
        sys.exit(2)


if __name__ == "__main__":
    main()
