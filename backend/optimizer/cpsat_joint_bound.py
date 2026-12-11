"""Date/segment relaxation for synthetic courses; never returns appointments.

Each valid schedule projects onto selected dates and a compatible pair of
patient/room free segments, regardless of its start grid. We ignore exact
start synchronization and ordering inside segments. Only OPTIMAL proves a
maximum of this relaxation. Fixed course sessions are deliberately unsupported.
"""
import json
import os
import sys
from collections import defaultdict
from datetime import date, datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_course import clock, workdays
from cpsat_date_time import free_segments, links


def room_key(value):
    value = value.strip()
    # Python casefold performs full Unicode expansions (for example ß -> ss),
    # while Go strings.EqualFold uses simple folding. Preserve non-ASCII
    # spelling here: splitting a shared room only weakens this upper bound.
    return value.lower() if value.isascii() else value


def joint_bound(data, seconds=10, daily_patterns=False):
    first = date.fromisoformat(data["startDate"])
    course = data.get("courseKey") or data["startDate"]
    plans = {p["patientNumber"]: p for p in data["plans"]}
    procedures = data["procedures"]
    occupied = data.get("occupied") or []
    if any(s.get("patientNumber") in plans and
           s.get("sourcePlanDate", "") in ("", course) for s in occupied):
        raise ValueError("joint bound does not support fixed course appointments")
    absences = data.get("absences") or {}
    week = workdays(data)
    model = cp_model.CpModel()
    by_day = defaultdict(dict)
    capacity = defaultdict(list)
    segments = {}
    demand = 0
    active = []

    def windows(d, resource):
        key = (d, resource)
        if key in segments:
            return segments[key]
        day = first + timedelta(days=d)
        work = week[day.isoweekday()]
        if not work["open"]:
            segments[key] = []
            return []
        midnight = datetime.combine(day, datetime.min.time())
        blocks = [(clock(b["start"]), clock(b["end"])) for b in work.get("breaks") or []]
        for s in occupied:
            if s.get("patientNumber") is not None and (
                resource[0] != "room" or room_key(s.get("room", "")) != resource[1]
            ):
                continue
            a = (datetime.fromisoformat(s["startAt"]) - midnight).total_seconds() / 60
            z = (datetime.fromisoformat(s["endAt"]) - midnight).total_seconds() / 60
            # Outward rounding of availability keeps this a relaxation even
            # for non-minute-aligned external occupancy.
            from math import ceil, floor
            blocks.append((ceil(a), floor(z)))
        segments[key] = free_segments(clock(work["start"]), clock(work["end"]), blocks)
        return segments[key]

    for n, plan in plans.items():
        offset = plan.get("startOffset", 0)
        for pid in plan["procedureIds"]:
            p = procedures[pid]
            required = plan["procedureCounts"][pid]
            if p.get("isOptional"):
                raise ValueError("joint bound expects mandatory demand")
            duration = p["durationMinutes"] + p.get("preparationMinutes", 0)
            if required < 0 or duration <= 0 or p["minIntervalDays"] < 1:
                raise ValueError("invalid mandatory series")
            demand += required
            room = room_key(p.get("room", ""))
            choices = {}
            for d in range(offset, offset + plan["stayDays"]):
                day = first + timedelta(days=d)
                if absences.get(str(n), {}).get(day.isoformat(), False):
                    continue
                patient_resource = ("patient", n)
                room_resource = ("room", room)
                pw = windows(d, patient_resource)
                rw = windows(d, room_resource) if room else [(0, 1440)]
                variants = []
                for i, (a, z) in enumerate(pw):
                    for j, (b, y) in enumerate(rw):
                        if min(z, y) - max(a, b) < duration:
                            continue
                        v = model.new_bool_var(f"w_{n}_{pid}_{d}_{i}_{j}")
                        variants.append(v)
                        capacity[d, patient_resource, i].append((v, duration))
                        if room:
                            capacity[d, room_resource, j].append((v, duration))
                if not variants:
                    continue
                take = model.new_bool_var(f"x_{n}_{pid}_{d}")
                model.add(sum(variants) == take)
                choices[d] = take
                by_day[d][n, pid] = take
                active.append(take)
            model.add(sum(choices.values()) <= required)
            weekly = p.get("defaultWeeklyCount") or 7
            if weekly < 1:
                weekly = 7
            for d in choices:
                model.add(sum(v for i, v in choices.items() if d <= i < d + 7)
                          <= weekly)
                model.add(sum(v for i, v in choices.items() if d <= i < d + p["minIntervalDays"]) <= 1)
    for (d, resource, i), group in capacity.items():
        a, z = segments[d, resource][i]
        model.add(sum(v * duration for v, duration in group) <= z-a)
    if daily_patterns:
        from cpsat_patient_bound import daily_constraints
        cache = {}
        # Each real schedule projects onto a feasible subset of procedures
        # for every patient-day. Compute necessary subset inequalities from
        # the patient/room intersection windows, including relaxing-first.
        # The room segment constraints above still couple all patients.
        for d, group in by_day.items():
            for n, plan in plans.items():
                ids = [pid for pid in plan["procedureIds"] if (n, pid) in group]
                if not ids or len(ids) > 16:
                    continue
                durations = tuple(procedures[pid]["durationMinutes"] +
                                  procedures[pid].get("preparationMinutes", 0) for pid in ids)
                pw = windows(d, ("patient", n))
                allowed = []
                relaxing = 0
                for i, pid in enumerate(ids):
                    p = procedures[pid]
                    room = room_key(p.get("room", ""))
                    rw = windows(d, ("room", room)) if room else [(0, 1440)]
                    allowed.append(tuple((max(a,b), min(z,y)) for a,z in pw for b,y in rw
                                         if min(z,y)-max(a,b) >= durations[i]))
                    if plan["severity"] == "high" and p.get("isRelaxing"):
                        relaxing |= 1 << i
                key = (tuple(allowed), durations, relaxing)
                if key not in cache:
                    cache[key] = daily_constraints(*key)
                cuts, max_minutes = cache[key]
                for subset, cap in cuts:
                    model.add(sum(group[n, ids[i]] for i in subset) <= cap)
                model.add(sum(group[n,pid] * durations[i] for i,pid in enumerate(ids)) <= max_minutes)
    for group in by_day.values():
        links(model, group, plans)
    model.maximize(sum(active))
    solver = cp_model.CpSolver()
    solver.parameters.max_time_in_seconds = seconds
    solver.parameters.num_search_workers = 4
    solver.parameters.random_seed = 1
    status = solver.solve(model)
    maximum = int(round(solver.objective_value)) if status == cp_model.OPTIMAL else None
    return {"demand": demand, "status": solver.status_name(status), "maximum": maximum,
            "relaxationIncumbent": int(round(solver.objective_value))
                if status in (cp_model.OPTIMAL, cp_model.FEASIBLE) else None,
            "provenShortage": demand-maximum if maximum is not None else None}


if __name__ == "__main__":
    seconds = float(os.environ.get("CLINIC_CP_JOINT_SECONDS", "10"))
    if not 0 < seconds <= 60:
        raise ValueError("invalid joint bound budget")
    json.dump(joint_bound(json.load(sys.stdin), seconds,
                          os.environ.get("CLINIC_CP_JOINT_DAILY_PATTERNS") == "1"), sys.stdout)
    print()
