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

from cpsat_validation import STEP, STAMP, require, workday_origins, validated_input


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
