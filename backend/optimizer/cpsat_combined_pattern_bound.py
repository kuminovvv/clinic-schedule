"""Coupled daily-pattern upper bound; ignores inter-patient start synchronization.

Every valid Go schedule projects to the exact patient-day patterns and room
capacity constraints below. Independent room and patient upper bounds are
additional valid inequalities on the same projected variables. Only OPTIMAL
is an exact maximum of this relaxation; a separate CP-SAT objective bound
remains a valid upper bound when the search is unfinished.
"""
import json
import math
import os
import sys
import time
from collections import defaultdict
from datetime import datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_course import clock
from cpsat_date_time import free_segments
from cpsat_patient_bound import build_patient, patient_bounds, prepare_input
from cpsat_room_bound import room_bounds


def room_capacities(model, entries, first, week, occupied):
    by_room = defaultdict(list)
    for (room, day), entries_on_day in entries.items():
        day_date = first + timedelta(days=day)
        work = week[day_date.isoweekday()]
        midnight = datetime.combine(day_date, datetime.min.time())
        blocks = [(clock(b["start"]), clock(b["end"])) for b in work.get("breaks") or []]
        for slot, a, z in occupied:
            if slot.get("patientNumber") is None or slot.get("room", "") == room:
                blocks.append((int((a-midnight).total_seconds()/60),
                               int((z-midnight).total_seconds()/60)))
        lengths = [z-a for a,z in free_segments(clock(work["start"]), clock(work["end"]), blocks)]
        model.add(sum(v*duration for v, duration in entries_on_day) <= sum(lengths))
        for threshold in set(duration for _, duration in entries_on_day):
            model.add(sum(v for v, duration in entries_on_day if duration >= threshold)
                      <= sum(length//threshold for length in lengths))
        by_room[room].extend(v for v, _ in entries_on_day)
    return by_room


def add_segment_coupling(model, plan_series, procedures, first, week, occupied, order_windows=False):
    """Assign every selected interval to compatible patient/room segments.

    A Go-valid appointment fits wholly within one work segment and one
    room-free segment. The assignment charges both resources; it need
    not determine exact starts or synchronize starts across patients.
    For a high-severity patient, relaxing intervals must be in the same
    or an earlier work segment than every normal interval that day.
    """
    segments = {}
    capacities = defaultdict(list)
    workloads = defaultdict(list)
    ordered_room_variants = defaultdict(list)

    def free(d, room):
        key = d, room
        if key not in segments:
            day = first + timedelta(days=d)
            work = week[day.isoweekday()]
            midnight = datetime.combine(day, datetime.min.time())
            blocks = [(clock(b["start"]), clock(b["end"])) for b in work.get("breaks") or []]
            for slot, a, z in occupied:
                if slot.get("patientNumber") is None or (room and slot.get("room", "") == room):
                    blocks.append((int((a-midnight).total_seconds()/60),
                                   int((z-midnight).total_seconds()/60)))
            segments[key] = free_segments(clock(work["start"]), clock(work["end"]), blocks)
        return segments[key]

    for plan, series in plan_series:
        n = plan["patientNumber"]
        relaxing = defaultdict(list)
        normal = defaultdict(list)
        for pid, choices in series.items():
            proc = procedures[pid]
            duration = proc["durationMinutes"] + proc.get("preparationMinutes", 0)
            room = proc.get("room", "")
            for d, take in choices.items():
                pw = free(d, "")
                rw = free(d, room)
                variants = []
                for i, (a, z) in enumerate(pw):
                    for j, (b, y) in enumerate(rw):
                        if min(z, y) - max(a, b) < duration:
                            continue
                        v = model.new_bool_var(f"seg_{n}_{pid}_{d}_{i}_{j}")
                        variants.append(v)
                        capacities[d, "patient", n, i].append((v, duration))
                        if room:
                            capacities[d, "room", room, j].append((v, duration))
                        if plan["severity"] == "high":
                            (relaxing if proc.get("isRelaxing") else normal)[d, i].append(v)
                            if order_windows:
                                is_relax = bool(proc.get("isRelaxing"))
                                workloads[n, d, i, is_relax].append((v, duration))
                                # Workload release/deadline cuts below use a
                                # common patient and room segment boundary.
                                # Skip differing boundaries (only weakens).
                                if room and a == b and z == y:
                                    ordered_room_variants[d, room, j, is_relax].append(
                                        (v, n, i))
                model.add(sum(variants) == take)
        # A split gate at every segment boundary forbids normal appointments
        # before that boundary whenever a relaxing appointment lies after it.
        for d, i in sorted(normal):
            before = [v for (day, j), vals in normal.items() if day == d and j <= i for v in vals]
            after = [v for (day, j), vals in relaxing.items() if day == d and j > i for v in vals]
            if before and after:
                gate = model.new_bool_var(f"order_{n}_{d}_{i}")
                model.add(sum(before) <= len(before) * gate)
                model.add(sum(after) <= len(after) * (1-gate))
                for v in before:
                    model.add_implication(v, gate)
                for v in after:
                    model.add_implication(v, gate.Not())
    for (d, kind, resource, i), group in capacities.items():
        a, z = free(d, resource if kind == "room" else "")[i]
        length = z-a
        model.add(sum(v*duration for v, duration in group) <= length)
        for threshold in set(duration for _, duration in group):
            model.add(sum(v for v, duration in group if duration >= threshold)
                      <= length//threshold)
    if order_windows:
        # A normal treatment must start after all relaxing work in its
        # patient segment; a relaxing treatment must end before all normal
        # work in that segment. In a homogeneous-duration room, intervals
        # forced into a prefix/suffix of length L fit at most floor(L/d).
        # This couples room packing with same-segment clinical ordering
        # without selecting exact starts or restricting the time grid.
        flags = {}
        for (d, room, j, is_relax), group in ordered_room_variants.items():
            durations = {duration for _, duration in capacities[d, "room", room, j]}
            if len(durations) != 1:
                continue
            duration, = durations
            a, z = free(d, room)[j]
            length = z-a
            full = length//duration
            for cap in range(full):
                threshold = length - (cap+1)*duration + 1
                candidates = []
                for v, n, i in group:
                    key = n, d, i, not is_relax
                    load = workloads[key]
                    if threshold > length-duration or threshold > sum(t for _, t in load):
                        continue
                    candidates.append((v, key, load))
                if len(candidates) <= cap:
                    continue
                forced = []
                for v, key, load in candidates:
                    flag_key = key, threshold
                    if flag_key not in flags:
                        heavy = model.new_bool_var(f"load_{key}_{threshold}")
                        expr = sum(take*t for take, t in load)
                        model.add(expr >= threshold).only_enforce_if(heavy)
                        model.add(expr < threshold).only_enforce_if(heavy.Not())
                        flags[flag_key] = heavy
                    heavy = flags[flag_key]
                    both = model.new_bool_var(f"forced_{v.index}_{threshold}")
                    model.add(both <= v)
                    model.add(both <= heavy)
                    model.add(both >= v+heavy-1)
                    forced.append(both)
                model.add(sum(forced) <= cap)


def combined_bound(data, seconds=5, patient_seconds=1, independent_rooms=True, decision_target=None,
                   segment_coupling=False, order_windows=False):
    began = time.monotonic()
    if not 0 < seconds <= 60:
        raise ValueError("invalid combined solve budget")
    if order_windows and not segment_coupling:
        raise ValueError("ordering window cuts require segment coupling")
    first, week, occupied, absences = prepare_input(data)
    procedures = data["procedures"]
    patient_result = patient_bounds(data, patient_seconds, pattern_model=True)
    room_result = []
    if independent_rooms:
        # The older room diagnostic uses Python full casefold. It is safe
        # here only if that is injective on the Go canonical room keys.
        keys = {p.get("room", "") for p in procedures.values()} | {
            s.get("room", "") for s, _, _ in occupied}
        if len({k.strip().casefold() for k in keys}) == len(keys):
            room_result = room_bounds(data)
    by_patient = {p["patientNumber"]: p["upper"] for p in patient_result["patients"]}

    model = cp_model.CpModel()
    entries = defaultdict(list)
    active = []
    plan_series = []
    for plan in data["plans"]:
        n = plan["patientNumber"]
        _, series, selected = build_patient(model, plan, procedures, first, week, occupied,
                                           absences.get(str(n), {}), pattern_model=True)
        model.add(sum(selected) <= by_patient[n])
        active.extend(selected)
        plan_series.append((plan, series))
        for pid, choices in series.items():
            proc = procedures[pid]
            room = proc.get("room", "")
            if room:
                duration = proc["durationMinutes"] + proc.get("preparationMinutes", 0)
                for d, take in choices.items():
                    entries[room, d].append((take, duration))
    by_room = room_capacities(model, entries, first, week, occupied)
    if segment_coupling:
        add_segment_coupling(model, plan_series, procedures, first, week, occupied, order_windows)
    for row in room_result:
        if row["status"] == "OPTIMAL" and row["maximum"] is not None:
            model.add(sum(by_room[row["room"]]) <= row["maximum"])
    demand = patient_result["demand"]
    prior_upper = min(patient_result["upper"], demand - sum(
        row["provenShortage"] for row in room_result if row["status"] == "OPTIMAL"))
    model.add(sum(active) <= prior_upper)
    if decision_target is None:
        model.maximize(sum(active))
    else:
        if not 1 <= decision_target <= demand:
            raise ValueError("invalid decision target")
        # Test the entire unrestricted relaxation. No dates are fixed.
        model.add(sum(active) >= decision_target)
    built = time.monotonic()
    solver = cp_model.CpSolver()
    solver.parameters.max_time_in_seconds = seconds
    solver.parameters.num_search_workers = 1
    solver.parameters.linearization_level = 2
    solver.parameters.random_seed = 1
    status = solver.solve(model)
    if decision_target is not None:
        if status == cp_model.INFEASIBLE:
            upper = min(prior_upper, decision_target - 1)
        elif status in (cp_model.OPTIMAL, cp_model.FEASIBLE, cp_model.UNKNOWN):
            upper = prior_upper
        else:
            raise RuntimeError(f"combined decision unexpected status {solver.status_name(status)}")
        return {"demand": demand, "status": "FEASIBLE" if status == cp_model.OPTIMAL else solver.status_name(status),
                "decisionStatus": solver.status_name(status), "testedTarget": decision_target,
                "maximum": None, "upper": upper,
                "relaxationIncumbent": sum(solver.value(v) for v in active)
                    if status in (cp_model.OPTIMAL, cp_model.FEASIBLE) else None,
                "provenShortage": demand-upper,
                "independentPatientUpper": patient_result["upper"],
                "independentRoomUpper": demand-sum(row["provenShortage"] for row in room_result
                                                    if row["status"] == "OPTIMAL"),
                "patients": patient_result["patients"], "rooms": room_result,
                "segmentCoupling": segment_coupling,
                "orderWindows": order_windows,
                "modelSeconds": built-began, "solveSeconds": time.monotonic()-built}
    if status not in (cp_model.OPTIMAL, cp_model.FEASIBLE, cp_model.UNKNOWN):
        raise RuntimeError(f"combined bound unexpected status {solver.status_name(status)}")
    incumbent = int(round(solver.objective_value)) if status in (cp_model.OPTIMAL, cp_model.FEASIBLE) else None
    maximum = incumbent if status == cp_model.OPTIMAL else None
    upper = prior_upper
    if maximum is not None:
        upper = maximum
    elif status == cp_model.FEASIBLE and math.isfinite(solver.best_objective_bound):
        upper = min(prior_upper, max(incumbent, math.ceil(solver.best_objective_bound)))
    return {"demand": demand, "status": solver.status_name(status), "maximum": maximum,
            "upper": upper, "relaxationIncumbent": incumbent, "provenShortage": demand-upper,
            "independentPatientUpper": patient_result["upper"],
            "independentRoomUpper": demand-sum(row["provenShortage"] for row in room_result
                                                if row["status"] == "OPTIMAL"),
            "patients": patient_result["patients"], "rooms": room_result,
            "segmentCoupling": segment_coupling,
            "orderWindows": order_windows,
            "modelSeconds": built-began, "solveSeconds": time.monotonic()-built}


if __name__ == "__main__":
    target = os.environ.get("CLINIC_CP_COMBINED_BOUND_TARGET", "")
    json.dump(combined_bound(json.load(sys.stdin),
                             float(os.environ.get("CLINIC_CP_COMBINED_BOUND_SECONDS", "5")),
                             float(os.environ.get("CLINIC_CP_PATIENT_BOUND_SECONDS", "1")),
                             decision_target=int(target) if target else None,
                             segment_coupling=os.environ.get("CLINIC_CP_COMBINED_BOUND_SEGMENTS") == "1",
                             order_windows=os.environ.get("CLINIC_CP_COMBINED_BOUND_ORDER_WINDOWS") == "1"),
              sys.stdout, ensure_ascii=False)
    print()
