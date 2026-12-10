"""Room-only relaxation. No appointment times are chosen.

Each valid schedule projects onto this relaxation: ignore patient competition,
ordering, prerequisites and start grids, but keep stays, absences, series
limits and room capacity after immutable blocks. An OPTIMAL count below demand
proves a shortage for that room, not that all remaining appointments fit together.
"""
import json
import os
import sys
import time
from collections import defaultdict
from datetime import date, datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_course import clock, workdays


def free_lengths(day, work, occupied, room):
    if not work["open"]:
        return []
    lo, hi = clock(work["start"]), clock(work["end"])
    blocks = [(clock(b["start"]), clock(b["end"]))
              for b in work.get("breaks") or []]
    for slot in occupied:
        if slot.get("patientNumber") is not None and slot.get("room", "").strip().casefold() != room:
            continue
        a = datetime.fromisoformat(slot["startAt"])
        z = datetime.fromisoformat(slot["endAt"])
        midnight = datetime.combine(day, datetime.min.time())
        blocks.append((int((a-midnight).total_seconds()/60),
                       int((z-midnight).total_seconds()/60)))
    free = []
    cursor = lo
    for a, z in sorted(blocks):
        a, z = max(lo, a), min(hi, z)
        if a >= z:
            continue
        if cursor < a:
            free.append(a-cursor)
        cursor = max(cursor, z)
    if cursor < hi:
        free.append(hi-cursor)
    return free


def room_pressure_order(data, groups):
    """Order room relaxations by an inexpensive volume-pressure estimate.

    This is only a time-budget priority, never a capacity bound: room free
    minutes are summed over the union of patient stay dates and all requested
    session minutes are compared with that availability. Exact room maxima
    still come exclusively from the CP-SAT model below.
    """
    first = date.fromisoformat(data["startDate"])
    week = workdays(data)
    occupied = data.get("occupied") or []
    absences = data.get("absences") or {}
    scores = {}
    for room, series in groups.items():
        active_days = set()
        demand_minutes = 0
        for plan, _, _, required, duration in series:
            demand_minutes += required * duration
            n = plan["patientNumber"]
            offset = plan.get("startOffset", 0)
            for d in range(offset, offset + plan["stayDays"]):
                day = first + timedelta(days=d)
                if not absences.get(str(n), {}).get(day.isoformat(), False):
                    active_days.add(day)
        available_minutes = sum(
            sum(free_lengths(day, week[day.isoweekday()], occupied, room))
            for day in active_days
        )
        pressure = (float("inf") if available_minutes == 0 else
                    demand_minutes / available_minutes)
        scores[room] = (pressure, demand_minutes - available_minutes,
                        demand_minutes)
    return sorted(groups, key=lambda room: (
        -scores[room][0], -scores[room][1], -scores[room][2], room))


def room_bounds(data, seconds=None):
    deadline = None if seconds is None else time.monotonic() + seconds
    first = date.fromisoformat(data["startDate"])
    week = workdays(data)
    occupied = data.get("occupied") or []
    absences = data.get("absences") or {}
    groups = defaultdict(list)
    for plan in data["plans"]:
        for pid in plan["procedureIds"]:
            p = data["procedures"][pid]
            room = p.get("room", "").strip().casefold()
            if not room or p.get("isOptional"):
                continue
            required = plan["procedureCounts"][pid]
            duration = p["durationMinutes"] + p.get("preparationMinutes", 0)
            if required <= 0:
                continue
            if duration <= 0 or p["minIntervalDays"] < 1:
                raise ValueError("room capacity requires positive duration and interval")
            groups[room].append((plan, pid, p, required, duration))
    result = []
    ordered = sorted(groups.items())
    if deadline is not None:
        # Within a shared budget, either prioritize obvious room pressure or
        # retain the historical workload order. The pressure score only
        # determines which exact relaxations get time first; it is not a cap.
        if os.environ.get("CLINIC_CP_ROOM_BOUND_PRIORITY") == "pressure":
            order = room_pressure_order(data, groups)
            ordered = [(room, groups[room]) for room in order]
        else:
            ordered.sort(key=lambda item: -sum(s[3]*s[4] for s in item[1]))
    for room, series in ordered:
        if deadline is not None and time.monotonic() >= deadline:
            break
        model = cp_model.CpModel()
        active = []
        by_day = defaultdict(list)
        windows = {}
        demand = sum(s[3] for s in series)
        for plan, pid, p, required, duration in series:
            n = plan["patientNumber"]
            offset = plan.get("startOffset", 0)
            last = offset + plan["stayDays"]
            choices = {}
            for d in range(offset, last):
                day = first + timedelta(days=d)
                if absences.get(str(n), {}).get(day.isoformat(), False):
                    continue
                if d not in windows:
                    windows[d] = free_lengths(day, week[day.isoweekday()], occupied, room)
                if not any(length >= duration for length in windows[d]):
                    continue
                take = model.new_bool_var(f"{n}_{pid}_{d}")
                choices[d] = take
                active.append(take)
                by_day[d].append((take, duration))
            model.add(sum(choices.values()) <= required)
            for d in choices:
                model.add(sum(v for i, v in choices.items() if d <= i < d+7)
                          <= (p.get("defaultWeeklyCount") or 7))
                model.add(sum(v for i, v in choices.items() if d <= i < d+p["minIntervalDays"]) <= 1)
        for d, group in by_day.items():
            lengths = windows[d]
            model.add(sum(v*duration for v, duration in group) <= sum(lengths))
            for threshold in set(duration for _, duration in group):
                model.add(sum(v for v, duration in group if duration >= threshold)
                          <= sum(length//threshold for length in lengths))
        model.maximize(sum(active))
        solver = cp_model.CpSolver()
        remaining = 2 if deadline is None else min(2, deadline-time.monotonic())
        if remaining <= 0:
            break
        solver.parameters.max_time_in_seconds = remaining
        solver.parameters.num_search_workers = 2
        solver.parameters.random_seed = 1
        status = solver.solve(model)
        maximum = int(round(solver.objective_value)) if status == cp_model.OPTIMAL else None
        result.append({"room": series[0][2]["room"], "demand": demand,
                       "status": solver.status_name(status), "maximum": maximum,
                       "provenShortage": demand-maximum if maximum is not None else None})
    return result


if __name__ == "__main__":
    raw = os.environ.get("CLINIC_CP_ROOM_BOUND_SECONDS")
    seconds = None if raw is None else float(raw)
    if seconds is not None and not 0 < seconds <= 60:
        raise ValueError("invalid room-bound solver budget")
    json.dump(room_bounds(json.load(sys.stdin), seconds), sys.stdout, ensure_ascii=False)
    print()
