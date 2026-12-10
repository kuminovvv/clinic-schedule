"""Independent exact-start Boolean model for mandatory course schedules.

No interval variables, room bounds, incumbent hints or compact-model imports.
Only an OPTIMAL count from the unrestricted count objective proves a maximum.
The input calendar and time grid are read from the current course configuration.
"""
from __future__ import annotations

import hashlib
import json
import os
import sys
import time
from collections import defaultdict
from datetime import date, datetime, timedelta

from ortools.sat.python import cp_model

STEP = 10  # Application default for callers that do not persist a time step.
STAMP = "%Y-%m-%dT%H:%M"


def require(condition, reason):
    if not condition:
        raise ValueError("grid-exact input: " + reason)


def clock(value):
    h, m = map(int, value.split(":"))
    require(0 <= h <= 24 and 0 <= m < 60 and h * 60 + m <= 1440,
            "invalid work clock")
    return h * 60 + m


def workday_origins(data):
    """Return each weekday's opening minute, the origin of the Go time grid."""
    return {w["weekday"]: clock(w["start"]) for w in data["settings"]["workWeek"]}


def validated_input(data, step=None, workday_relative_grid=False):
    """Reject inputs outside the proof's deliberately restricted semantics."""
    start = date.fromisoformat(data["startDate"])
    course = data.get("courseKey") or data["startDate"]
    require(not data.get("searchHint"), "no incumbent restriction or hint")
    cfg = data["settings"]
    step = step or cfg.get("timeStepMinutes") or STEP
    require(type(step) is int and 1 <= step <= 120, "valid configured time step required")
    week = cfg["workWeek"]
    require(len(week) == 7 and {w["weekday"] for w in week} == set(range(1, 8)),
            "explicit seven-day work week required")
    origins = workday_origins(data)
    work = {}
    for w in week:
        wd = w["weekday"]
        begin, end = clock(w["start"]), clock(w["end"])
        blocks = sorted((clock(b["start"]), clock(b["end"])) for b in w.get("breaks") or [])
        require(begin < end, "valid work window required")
        origin = begin if workday_relative_grid else 0
        cursor = begin
        segments = []
        for lo, hi in blocks:
            require(begin <= lo < hi <= end and lo >= cursor,
                    "breaks must be valid and non-overlapping")
            if w["open"] and cursor < lo:
                segments.append(((cursor - origin + step - 1) // step, (lo - origin) // step))
            cursor = hi
        if w["open"] and cursor < end:
            segments.append(((cursor - origin + step - 1) // step, (end - origin) // step))
        work[wd] = segments if w["open"] else []

    plans = data["plans"]
    procedures = data["procedures"]
    patients = {p["patientNumber"] for p in plans}
    require(len(patients) == len(plans) and all(n > 0 for n in patients),
            "unique positive patient numbers required")
    # Use exact raw room names. The Go harness verifies raw equality against
    # strings.EqualFold/TrimSpace on every catalog and occupied room pair.
    # Also reject collisions under Python's casefold in this independent model.
    rooms = set()
    durations = {}
    for pid, p in procedures.items():
        room = p.get("room", "") or ""
        require(room.strip() == room, "room names must be canonical")
        if room:
            rooms.add(room)
        duration = p["durationMinutes"] + p.get("preparationMinutes", 0)
        require(not p.get("isOptional") and 0 < duration <= 420 and duration % step == 0,
                "positive mandatory combined duration divisible by step required")
        require(1 <= p["minIntervalDays"] <= 365 and 1 <= p["defaultWeeklyCount"] <= 7,
                "explicit valid spacing and weekly limit required")
        durations[pid] = duration // step
    require(len({r.casefold() for r in rooms}) == len(rooms), "room normalization collision")

    horizon = 0
    demand = 0
    for plan in plans:
        n = plan["patientNumber"]
        offset, stay = plan.get("startOffset", 0), plan["stayDays"]
        require(0 <= offset and 1 <= stay <= 365, "invalid stay")
        horizon = max(horizon, offset + stay)
        require(plan["arrivalDate"] == (start + timedelta(days=offset)).isoformat()
                and plan["departureDate"] == (start + timedelta(days=offset + stay - 1)).isoformat(),
                "stay dates must agree with offsets")
        require(plan["severity"] in ("high", "medium", "low"), "unexpected severity")
        ids = plan["procedureIds"]
        counts = plan["procedureCounts"]
        require(len(set(ids)) == len(ids) and set(ids) == set(counts)
                and set(ids) <= procedures.keys(), "explicit requested series required")
        require(all(1 <= counts[pid] <= 365 for pid in ids), "positive session counts required")
        demand += sum(counts.values())
        require(not plan.get("procedurePrerequisiteOverrides")
                and not plan.get("procedurePrerequisiteAlternatives"), "unsupported prerequisite form")
        prep_counts = defaultdict(int)
        for target, prep in (plan.get("procedurePrerequisites") or {}).items():
            require(plan["severity"] == "high" and target in ids and prep in ids
                    and not procedures[target]["isRelaxing"] and procedures[prep]["isRelaxing"],
                    "prerequisites must be selected distinct relaxing preparations")
            prep_counts[prep] += counts[target]
        require(all(counts[prep] >= required for prep, required in prep_counts.items()),
                "insufficient prescribed preparation count")
    require(0 < demand <= 3000 and horizon <= 365, "course limits")
    days = [start + timedelta(days=d) for d in range(horizon)]
    absences = data.get("absences") or {}
    require(set(absences) <= {str(n) for n in patients}, "unknown absent patient")
    for plan in plans:
        offset = plan.get("startOffset", 0)
        valid_dates = {d.isoformat() for d in days[offset:offset + plan["stayDays"]]}
        require(all(day in valid_dates and value is True
                    for day, value in absences.get(str(plan["patientNumber"]), {}).items()),
                "invalid absence")

    # Fixed appointments from this course are excluded by the caller. External
    # occupancy remains immutable and is applied to its room or globally.
    busy = defaultdict(list)
    for row in data.get("occupied") or []:
        require(row.get("patientNumber") not in patients and row.get("sourcePlanDate") != course,
                "same-course occupancy must be represented as a fixed appointment")
        room = row.get("room", "") or ""
        patient = row.get("patientNumber")
        # Go treats an appointment without a patient as a global closure,
        # regardless of whether the record also names a room.
        if patient is None:
            busy_room = ""
        elif room and room in rooms:
            busy_room = room
        else:
            continue
        a, z = datetime.fromisoformat(row["startAt"]), datetime.fromisoformat(row["endAt"])
        require(a.tzinfo is None and z.tzinfo is None and a.second == a.microsecond == z.second == z.microsecond == 0
                and a.date() == z.date() and a < z, "single-day minute occupancy required")
        d = (a.date() - start).days
        require(0 <= d < horizon, "occupancy outside course")
        origin = origins[days[d].isoweekday()] if workday_relative_grid else 0
        lo, hi = a.hour * 60 + a.minute - origin, z.hour * 60 + z.minute - origin
        # Keep endpoints in workday-relative minutes, so even an off-grid
        # closure is not rounded when excluding exact grid start options.
        busy[busy_room, d].append((lo, hi))
    return days, work, durations, busy, absences, demand


def solve(data, seconds=None, workers=None, seed=None):
    began = time.monotonic()
    step = int(os.environ.get("CLINIC_CP_TIME_UNIT_MINUTES") or
               data.get("settings", {}).get("timeStepMinutes") or STEP)
    days, work, durations, busy, absences, demand = validated_input(
        data, step, workday_relative_grid=True)
    origins = workday_origins(data)
    seconds = float(os.environ.get("CLINIC_CP_GRID_SECONDS", "5")) if seconds is None else seconds
    workers = int(os.environ.get("CLINIC_CP_GRID_WORKERS", "1")) if workers is None else workers
    seed = int(os.environ.get("CLINIC_CP_GRID_SEED", "1")) if seed is None else seed
    require(0 < seconds <= 60 and 1 <= workers <= 4 and 0 <= seed <= 2147483647,
            "invalid solver budget")
    model = cp_model.CpModel()
    presence = {}
    options = []
    patient_slots, room_slots = defaultdict(list), defaultdict(list)
    patient_day = defaultdict(list)
    room_day = defaultdict(list)
    phase = {}
    procs = data["procedures"]
    for p in data["plans"]:
        n = p["patientNumber"]
        offset, stay = p.get("startOffset", 0), p["stayDays"]
        for pid in p["procedureIds"]:
            proc = procs[pid]
            duration, room = durations[pid], proc.get("room", "") or ""
            series = {}
            for d in range(offset, offset + stay):
                day = days[d]
                if absences.get(str(n), {}).get(day.isoformat()):
                    continue
                starts = []
                for lo, hi in work[day.isoweekday()]:
                    for t in range(lo, hi - duration + 1):
                        blocked = busy.get(("", d), [])
                        if room:
                            blocked = blocked + busy.get((room, d), [])
                        if any(t * step < z and (t + duration) * step > a for a, z in blocked):
                            continue
                        x = model.new_bool_var(f"x_{n}_{pid}_{d}_{t}")
                        starts.append(x)
                        options.append((n, pid, d, t, duration, x))
                        for s in range(t, t + duration):
                            patient_slots[n, d, s].append(x)
                            if room:
                                room_slots[room, d, s].append(x)
                        if p["severity"] == "high":
                            # A monotone Boolean phase represents whether normal
                            # treatment may start by this tick. A selected
                            # relaxing treatment forces the last occupied tick
                            # to be in the relaxing phase; a normal treatment
                            # forces its first tick to be in the normal phase.
                            tick = t + duration - 1 if proc["isRelaxing"] else t
                            key = (n, d, tick)
                            if key not in phase:
                                phase[key] = model.new_bool_var(f"phase_{n}_{d}_{tick}")
                            model.add_implication(x, ~phase[key] if proc["isRelaxing"] else phase[key])
                if starts:
                    y = model.new_bool_var(f"day_{n}_{pid}_{d}")
                    model.add(sum(starts) == y)
                    presence[n, pid, d] = y
                    series[d] = y
                    patient_day[n, d].append((y, duration))
                    if room:
                        room_day[room, d].append((y, duration))
            model.add(sum(series.values()) <= p["procedureCounts"][pid])
            for d in series:
                window = [v for i, v in series.items() if d <= i < d + 7]
                if len(window) > proc["defaultWeeklyCount"]:
                    model.add(sum(window) <= proc["defaultWeeklyCount"])
                gap = proc["minIntervalDays"]
                if gap > 1:
                    window = [v for i, v in series.items() if d <= i < d + gap]
                    if len(window) > 1:
                        model.add_at_most_one(window)
        for d in range(offset, offset + stay):
            uses = defaultdict(list)
            for target, prep in (p.get("procedurePrerequisites") or {}).items():
                y = presence.get((n, target, d))
                if y is not None:
                    uses[prep].append(y)
            for prep, targets in uses.items():
                # Each preparation can occur at most once per day. Thus
                # the sum <= its presence enforces distinct witnesses, and
                # relaxing-first already guarantees the witness finishes first.
                model.add(sum(targets) <= presence.get((n, prep, d), 0))

    for group in (patient_slots, room_slots):
        for variables in group.values():
            if len(variables) > 1:
                model.add_at_most_one(variables)
    by_day_phase = defaultdict(list)
    for (n, d, t), v in phase.items():
        by_day_phase[n, d].append((t, v))
    for items in by_day_phase.values():
        ordered = sorted(items)
        for (_, earlier), (_, later) in zip(ordered, ordered[1:]):
            model.add_implication(earlier, later)

    # Redundant necessary daily resource bounds derived directly from the
    # allowed ticks. They do not restrict any feasible exact-start assignment.
    for (n, d), group in patient_day.items():
        model.add(sum(y * duration for y, duration in group) <=
                  sum(hi - lo for lo, hi in work[days[d].isoweekday()]))
    for (room, d), group in room_day.items():
        # A tick is unavailable if any part of it intersects external room
        # occupancy. This counts exactly the ticks usable by grid starts.
        capacity = sum(
            not any(t * step < z and (t + 1) * step > a
                    for a, z in busy.get((room, d), []) + busy.get(("", d), []))
            for lo, hi in work[days[d].isoweekday()] for t in range(lo, hi))
        model.add(sum(y * duration for y, duration in group) <= capacity)

    objective = sum(presence.values())
    model.add(objective <= demand)
    model.maximize(objective)
    solver = cp_model.CpSolver()
    solver.parameters.max_time_in_seconds = seconds
    solver.parameters.num_search_workers = workers
    solver.parameters.random_seed = seed
    built = time.monotonic()
    status = solver.solve(model)
    feasible = status in (cp_model.OPTIMAL, cp_model.FEASIBLE)
    rows = []
    if feasible:
        for n, pid, d, t, duration, x in options:
            if solver.boolean_value(x):
                stamp = datetime.combine(days[d], datetime.min.time()) + timedelta(
                    minutes=origins[days[d].isoweekday()] + t * step)
                rows.append({"patientNumber": n, "procedureId": pid, "startAt": stamp.strftime(STAMP),
                             "endAt": (stamp + timedelta(minutes=duration * step)).strftime(STAMP)})
        rows.sort(key=lambda r: (r["startAt"], r["patientNumber"], r["procedureId"]))
        assert len(rows) == round(solver.objective_value)
    return {"optimizerStatus": solver.status_name(status),
            "appointments": rows if feasible else None,
            "scheduledCount": len(rows) if feasible else None,
            "unscheduledCount": demand - len(rows) if feasible else None,
            "demand": demand,
            "maximum": len(rows) if status == cp_model.OPTIMAL else None,
            "bestObjectiveBound": solver.best_objective_bound,
            "modelSeconds": built - began, "solveSeconds": time.monotonic() - built,
            "variables": len(model.proto.variables), "constraints": len(model.proto.constraints),
            "startOptions": len(options), "workers": workers, "budgetSeconds": seconds, "seed": seed}


def main():
    try:
        payload = sys.stdin.buffer.read()
        result = solve(json.loads(payload))
        result["inputSHA256"] = hashlib.sha256(payload).hexdigest()
        print(json.dumps(result, ensure_ascii=False))
    except (ValueError, KeyError, TypeError, RuntimeError) as exc:
        print(f"grid-exact error: {exc}", file=sys.stderr)
        sys.exit(2)


if __name__ == "__main__":
    main()
