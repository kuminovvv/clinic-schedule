"""Independent exact patient maxima for mandatory course schedules.

Ignore competition between different patients' new room bookings. Within a
patient, keep all medical rules and immutable global/room blocks. No start
grid is imposed: every integer-minute schedule is represented.

Room names in this payload must already be normalized with Go's
roomKey (Unicode simple folding, not Python's full casefold).
"""
import json
import math
import os
import sys
import time
from datetime import date, datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_course import clock, workdays
from cpsat_date_time import free_segments


def _daily_feasible(windows, durations, relaxing_mask):
    """Exact daily time feasibility, represented by subset cardinality cuts.

    Earliest finishing time dominates every later finish for the same subset:
    appending a procedure only needs a free window after that finish. For a
    high-severity patient, a relaxing procedure cannot follow a normal one.
    Every feasible subset is reachable by removing its last procedure.
    """
    size = len(durations)
    all_mask = (1 << size) - 1
    normal_mask = all_mask ^ relaxing_mask
    finish = [None] * (all_mask + 1)
    finish[0] = 0
    rank = [0] * len(finish)
    max_minutes = 0
    minutes = [0] * len(finish)
    for mask in range(1, len(finish)):
        low = mask & -mask
        minutes[mask] = minutes[mask ^ low] + durations[low.bit_length() - 1]
        bits = mask
        while bits:
            bit = bits & -bits
            bits ^= bit
            prev = mask ^ bit
            rank[mask] = max(rank[mask], rank[prev])
            if finish[prev] is None or (bit & relaxing_mask and prev & normal_mask):
                continue
            i = bit.bit_length() - 1
            for lo, hi in windows[i]:
                end = max(lo, finish[prev]) + durations[i]
                if end <= hi:
                    if finish[mask] is None or end < finish[mask]:
                        finish[mask] = end
                    break
        if finish[mask] is not None:
            rank[mask] = mask.bit_count()
            max_minutes = max(max_minutes, minutes[mask])

    return finish, rank, max_minutes


def daily_constraints(windows, durations, relaxing_mask):
    finish, rank, max_minutes = _daily_feasible(windows, durations, relaxing_mask)
    size = len(durations)
    all_mask = (1 << size) - 1
    # For every subset S, sum(x in S) <= rank(S), the largest feasible
    # subset of S. An infeasible S violates its own inequality. Keep only
    # maximal sets of each rank; a same-rank superset implies the smaller cut.
    cuts = []
    for mask, count in enumerate(rank):
        if count == mask.bit_count():
            continue
        missing = all_mask ^ mask
        while missing:
            bit = missing & -missing
            missing ^= bit
            if rank[mask | bit] == count:
                break
        else:
            cuts.append((tuple(i for i in range(size) if mask & (1 << i)), count))
    return cuts, max_minutes


def maximal_patterns(windows, durations, relaxing_mask):
    """Every feasible set is a subset of some maximal feasible pattern."""
    finish, _, _ = _daily_feasible(windows, durations, relaxing_mask)
    all_mask = len(finish) - 1
    return [mask for mask, end in enumerate(finish) if end is not None and
            not any(finish[mask | (1 << i)] is not None
                    for i in range(len(durations)) if not mask & (1 << i))]


def add_patterns(model, daily, patterns, name):
    # A convex combination of maximal feasible patterns dominates every
    # feasible subset. With Boolean selectors this represents exactly all
    # feasible sets; the LP relaxation also sees their convex hull.
    choices = [model.new_bool_var(f"pat_{name}_{mask}") for mask in patterns]
    model.add_exactly_one(choices)
    for i, take in enumerate(daily):
        model.add(take <= sum(v for mask, v in zip(patterns, choices) if mask & (1 << i)))


def _minute_stamp(value):
    stamp = datetime.fromisoformat(value)
    if stamp.tzinfo is not None or stamp.second or stamp.microsecond:
        raise ValueError("patient bound requires naive minute-aligned occupancy")
    return stamp


def _options(plan, procedures):
    if plan["severity"] != "high":
        return {}
    choices = {k: [v] for k, v in (plan.get("procedurePrerequisites") or {}).items() if v}
    choices.update({k: v for k, v in (plan.get("procedurePrerequisiteAlternatives") or {}).items() if v})
    for target, options in choices.items():
        # Under the admitted Go plan rules all prerequisite sessions relax,
        # and targets do not. Relaxing-first then proves the witness ordering.
        if procedures[target].get("isRelaxing") or any(
                not procedures[p].get("isRelaxing") or procedures[p].get("isOptional")
                for p in options):
            raise ValueError("patient bound requires relaxing preparations and normal targets")
    return choices


def build_patient(model, plan, procedures, first, week, occupied, absences, pattern_model=False):
    n = plan["patientNumber"]
    ids = plan["procedureIds"]
    if len(ids) != len(set(ids)) or len(ids) > 16:
        raise ValueError("patient bound requires unique procedures (at most 16)")
    durations = []
    counts = []
    intervals = []
    weekly = []
    rooms = []
    relaxing_mask = 0
    for i, pid in enumerate(ids):
        proc = procedures[pid]
        duration = proc["durationMinutes"] + proc.get("preparationMinutes", 0)
        required = plan["procedureCounts"][pid]
        if proc.get("isOptional") or duration <= 0 or required < 0 or proc["minIntervalDays"] < 1:
            raise ValueError("patient bound requires valid mandatory series")
        durations.append(duration)
        counts.append(required)
        intervals.append(proc["minIntervalDays"])
        limit = proc.get("defaultWeeklyCount", 0)
        weekly.append(limit if limit > 0 else 7)
        rooms.append(proc.get("room", ""))
        if plan["severity"] == "high" and proc.get("isRelaxing"):
            relaxing_mask |= 1 << i
    if plan["stayDays"] < 1:
        raise ValueError("invalid stay")
    options = _options(plan, procedures)
    demand = sum(counts)
    series = [dict() for _ in ids]
    cache = {}
    for d in range(plan.get("startOffset", 0), plan.get("startOffset", 0) + plan["stayDays"]):
        day = first + timedelta(days=d)
        work = week[day.isoweekday()]
        if not work["open"] or absences.get(day.isoformat(), False):
            continue
        lo, hi = clock(work["start"]), clock(work["end"])
        midnight = datetime.combine(day, datetime.min.time())
        breaks = [(clock(b["start"]), clock(b["end"])) for b in work.get("breaks") or []]
        blocks = []
        for slot, a, z in occupied:
            if z <= midnight or a >= midnight + timedelta(days=1):
                continue
            blocks.append((slot, int((a - midnight).total_seconds() / 60),
                           int((z - midnight).total_seconds() / 60)))
        windows = tuple(tuple(free_segments(lo, hi, breaks + [
            (a, z) for slot, a, z in blocks
            if slot.get("patientNumber") is None or
            (room and room == slot.get("room", ""))
        ])) for room in rooms)
        if windows not in cache:
            cuts, max_minutes = daily_constraints(windows, durations, relaxing_mask)
            patterns = maximal_patterns(windows, durations, relaxing_mask) if pattern_model else []
            cache[windows] = cuts, max_minutes, patterns
        cuts, max_minutes, patterns = cache[windows]
        daily = [model.new_bool_var(f"x_{i}_{d}") for i in range(len(ids))]
        for i, v in enumerate(daily):
            series[i][d] = v
        for group, cap in cuts:
            model.add(sum(daily[i] for i in group) <= cap)
        model.add(sum(v * duration for v, duration in zip(daily, durations)) <= max_minutes)
        if pattern_model:
            add_patterns(model, daily, patterns, f"{n}_{d}")

        # One distinct selected same-day preparation per selected target.
        # Since all eligible preparations relax and all targets are normal,
        # every witness can precede its target in any feasible daily order.
        selected = dict(zip(ids, daily))
        used = {}
        for target, preps in options.items():
            if target not in selected:
                continue
            witnesses = []
            for prep in set(preps):
                if prep not in selected:
                    continue
                w = model.new_bool_var(f"pair_{target}_{prep}_{d}")
                model.add_implication(w, selected[prep])
                witnesses.append(w)
                used.setdefault(prep, []).append(w)
            model.add(sum(witnesses) == selected[target])
        for witnesses in used.values():
            model.add(sum(witnesses) <= 1)

    active = []
    for i, choices in enumerate(series):
        model.add(sum(choices.values()) <= counts[i])
        active.extend(choices.values())
        for d in choices:
            model.add(sum(v for k, v in choices.items() if d <= k < d + 7) <= weekly[i])
            if intervals[i] > 1:
                model.add(sum(v for k, v in choices.items() if d <= k < d + intervals[i]) <= 1)
    return demand, dict(zip(ids, series)), active


def _one_patient(plan, procedures, first, week, occupied, absences, seconds, pattern_model=False):
    began = time.monotonic()
    n = plan["patientNumber"]
    model = cp_model.CpModel()
    demand, _, active = build_patient(model, plan, procedures, first, week,
                                      occupied, absences, pattern_model)
    model.maximize(sum(active))
    solver = cp_model.CpSolver()
    solver.parameters.max_time_in_seconds = seconds
    solver.parameters.num_search_workers = 1
    solver.parameters.random_seed = 1
    if pattern_model:
        solver.parameters.linearization_level = 2
    status = solver.solve(model)
    if status not in (cp_model.OPTIMAL, cp_model.FEASIBLE, cp_model.UNKNOWN):
        raise RuntimeError(f"patient bound unexpected status {solver.status_name(status)}")
    incumbent = int(round(solver.objective_value)) if status in (cp_model.OPTIMAL, cp_model.FEASIBLE) else None
    maximum = incumbent if status == cp_model.OPTIMAL else None
    # A feasible incumbent is not an upper bound. CP-SAT's separate best
    # objective bound is valid for its maximization model even before OPTIMAL.
    # Round upward conservatively, and otherwise fall back to prescribed demand.
    upper = demand
    if maximum is not None:
        upper = maximum
    elif status == cp_model.FEASIBLE and math.isfinite(solver.best_objective_bound):
        upper = min(demand, max(incumbent, math.ceil(solver.best_objective_bound)))
    return {"patientNumber": n, "demand": demand, "status": solver.status_name(status),
            "maximum": maximum, "upper": upper, "relaxationIncumbent": incumbent,
            "provenShortage": demand - upper, "seconds": time.monotonic() - began}


def prepare_input(data):
    if not data.get("roomKeysCanonical"):
        raise ValueError("patient bound requires Go-canonicalized room keys")
    first = date.fromisoformat(data["startDate"])
    course = data.get("courseKey") or data["startDate"]
    plans = data["plans"]
    patients = {p["patientNumber"] for p in plans}
    if len(patients) != len(plans):
        raise ValueError("duplicate patient number")
    occupied = []
    for slot in data.get("occupied") or []:
        if slot.get("patientNumber") in patients and slot.get("sourcePlanDate", "") in ("", course):
            raise ValueError("patient bound does not support fixed course appointments")
        a, z = _minute_stamp(slot["startAt"]), _minute_stamp(slot["endAt"])
        if a >= z:
            raise ValueError("invalid occupancy")
        occupied.append((slot, a, z))
    week = workdays(data)
    absences = data.get("absences") or {}
    return first, week, occupied, absences


def patient_bounds(data, seconds=1, pattern_model=False):
    if not 0 < seconds <= 60:
        raise ValueError("invalid per-patient solve budget")
    first, week, occupied, absences = prepare_input(data)
    plans = data["plans"]
    rows = [_one_patient(p, data["procedures"], first, week, occupied,
                         absences.get(str(p["patientNumber"]), {}), seconds, pattern_model) for p in plans]
    demand = sum(r["demand"] for r in rows)
    upper = sum(r["upper"] for r in rows)
    exact = all(r["maximum"] is not None for r in rows)
    return {"demand": demand, "status": "OPTIMAL" if exact else "PARTIAL",
            "maximum": upper if exact else None, "upper": upper,
            "provenShortage": demand - upper, "patients": rows}


if __name__ == "__main__":
    json.dump(patient_bounds(json.load(sys.stdin),
                             float(os.environ.get("CLINIC_CP_PATIENT_BOUND_SECONDS", "1")),
                             os.environ.get("CLINIC_CP_PATIENT_BOUND_PATTERNS") == "1"), sys.stdout)
    print()
