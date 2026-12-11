"""Target-count decision search for the guarded synthetic cp30 fixtures.

Each solution obeys all original constraints. Room relaxation optima only
tighten necessary count constraints; at their sum, every room quota must
be saturated. Restricted date searches never constitute global proofs.
"""
import json
import os
import sys
import time
from collections import Counter, defaultdict
from datetime import date, datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_grid_exact import validated_input, require, STEP, STAMP
from cpsat_room_bound import room_bounds


def solve(data, target, modes=("room", "patient", "full"), seconds=8, workers=2, seed=1):
    began = time.monotonic()
    hints = data.get("searchHint") or []
    original = dict(data, searchHint=None)
    days, work, durations, busy, absences, demand = validated_input(original)
    require(len(hints) < target <= demand and hints, "target must improve incumbent")
    require(0 < seconds <= (120 if modes == ("date-master",) or modes == ["date-master"] else 60) and 1 <= workers <= 4, "invalid target budget")
    procs = data["procedures"]
    raw_rooms = {p["room"]: p["room"] for p in procs.values()}
    caps = {}
    for b in room_bounds(original):
        room = raw_rooms[b["room"]]
        require(room not in caps, "duplicate room bound")
        caps[room] = b["maximum"] if b["status"] == "OPTIMAL" else b["demand"]
        require(0 <= caps[room] <= b["demand"], "invalid room bound")
    require(sum(caps.values()) == target, "target differs from independently computed room upper")
    hint = {}
    for row in hints:
        start = datetime.fromisoformat(row["startAt"])
        end = datetime.fromisoformat(row["endAt"])
        d = (start.date() - days[0]).days
        t = start.hour * 60 + start.minute
        pid = row["procedureId"]
        key = (row["patientNumber"], pid, d)
        require(key not in hint and t % STEP == 0 and end - start == timedelta(minutes=durations[pid] * STEP),
                "unrepresentable incumbent row")
        hint[key] = t // STEP
    room_counts = Counter(procs[pid]["room"] for _, pid, _ in hint)
    require(all(room_counts[r] <= cap for r, cap in caps.items()), "incumbent contradicts room bound")
    critical_rooms = {r for r, cap in caps.items() if room_counts[r] < cap}
    series_counts = Counter((n, pid) for n, pid, _ in hint)
    critical_patients = {p["patientNumber"] for p in data["plans"]
                         if any(procs[pid]["room"] in critical_rooms
                                and series_counts[p["patientNumber"], pid] < p["procedureCounts"][pid]
                                for pid in p["procedureIds"])}
    print(f"TARGET caps={caps} incumbentRooms={dict(room_counts)} criticalRooms={critical_rooms} criticalPatients={critical_patients}", file=sys.stderr, flush=True)

    attempts = []
    for mode in modes:
        if mode == "date-master":
            from cpsat_target_date_master import date_target
            rows, report = date_target(data, days, work, durations, busy, absences,
                                       caps, hint, target, seconds, workers, seed)
            attempts.append(report)
            print("TARGET_ATTEMPT " + json.dumps(report), file=sys.stderr, flush=True)
            if rows is not None:
                return dict(appointments=rows, optimizerStatus="FEASIBLE",
                            scheduledCount=len(rows), unscheduledCount=demand-len(rows),
                            attempts=attempts, roomUpper=target, elapsed=time.monotonic()-began)
            continue
        require(mode in ("room", "patient", "full"), "unknown target mode")
        model = cp_model.CpModel()
        entries = {}
        pd, rd = defaultdict(list), defaultdict(list)
        room_vars = defaultdict(list)
        for p in data["plans"]:
            n = p["patientNumber"]
            released = {pid for pid in p["procedureIds"] if procs[pid]["room"] in critical_rooms}
            # A linked target or preparation needs its partner's dates free.
            for target_pid, prep in (p.get("procedurePrerequisites") or {}).items():
                if target_pid in released or prep in released:
                    released.update((target_pid, prep))
            if mode == "full" or (mode == "patient" and n in critical_patients):
                released.update(p["procedureIds"])
            offset, stay = p.get("startOffset", 0), p["stayDays"]
            for pid in p["procedureIds"]:
                proc = procs[pid]
                room, duration = proc["room"], durations[pid]
                series = {}
                for d in range(offset, offset + stay):
                    day = days[d]
                    if absences.get(str(n), {}).get(day.isoformat()):
                        continue
                    key = n, pid, d
                    if pid not in released and key not in hint:
                        continue
                    allowed = [t for lo, hi in work[day.isoweekday()] for t in range(lo, hi - duration + 1)
                               if all(t * STEP >= z or (t + duration) * STEP <= a for a, z in busy[room, d])]
                    if not allowed:
                        continue
                    take = model.new_bool_var(f"x_{n}_{pid}_{d}")
                    at = model.new_int_var_from_domain(cp_model.Domain.from_values(allowed), f"t_{n}_{pid}_{d}")
                    interval = model.new_optional_fixed_size_interval_var(at, duration, take, f"i_{n}_{pid}_{d}")
                    e = take, at, duration, interval, proc["isRelaxing"]
                    entries[key] = e
                    pd[n,d].append(e)
                    rd[room,d].append(e)
                    room_vars[room].append(take)
                    series[d] = take
                    if pid not in released:
                        model.add(take == 1)
                    model.add_hint(take, int(key in hint))
                    model.add_hint(at, hint.get(key, allowed[0]))
                    if key in hint:
                        require(hint[key] in allowed, "incumbent outside start domain")
                # In rooms with full demand quota, every series must be full.
                room_demand = sum(q["procedureCounts"][j] for q in data["plans"]
                                  for j in q["procedureIds"] if procs[j]["room"] == room)
                required = p["procedureCounts"][pid]
                if caps[room] == room_demand:
                    model.add(sum(series.values()) == required)
                else:
                    model.add(sum(series.values()) <= required)
                for d in series:
                    for length, limit in ((7, proc["defaultWeeklyCount"]), (proc["minIntervalDays"], 1)):
                        relevant = [v for i,v in series.items() if d <= i < d + length]
                        if len(relevant) > limit:
                            model.add(sum(relevant) <= limit)
            if p["severity"] == "high":
                for d in range(offset, offset + stay):
                    group = pd[n,d]
                    for a in group:
                        if not a[4]:
                            continue
                        for b in group:
                            if not b[4]:
                                model.add(a[1] + a[2] <= b[1]).only_enforce_if([a[0],b[0]])
                    used = defaultdict(list)
                    for target_pid, prep in (p.get("procedurePrerequisites") or {}).items():
                        if (n,target_pid,d) in entries:
                            used[prep].append(entries[n,target_pid,d][0])
                    for prep, targets in used.items():
                        pe = entries.get((n,prep,d))
                        model.add(sum(targets) <= (pe[0] if pe else 0))
        require(set(hint) <= entries.keys(), "incumbent lost from model")
        for r, cap in caps.items():
            model.add(sum(room_vars[r]) == cap)
        model.add(sum(e[0] for e in entries.values()) == target)
        for is_room, groups in ((False,pd),(True,rd)):
            for (resource,d), group in groups.items():
                if not group:
                    continue
                model.add_no_overlap([e[3] for e in group])
                # Split into connected free tick segments; lengths provide
                # necessary weighted and threshold count packing inequalities.
                lengths = []
                for lo, hi in work[days[d].isoweekday()]:
                    length = 0
                    for tick in range(lo, hi):
                        blocked = is_room and any(tick * STEP < z and (tick+1)*STEP > a
                                                  for a,z in busy[resource,d])
                        if blocked:
                            if length:
                                lengths.append(length)
                            length = 0
                        else:
                            length += 1
                    if length:
                        lengths.append(length)
                model.add(sum(e[0]*e[2] for e in group) <= sum(lengths))
                for threshold in {e[2] for e in group}:
                    model.add(sum(e[0] for e in group if e[2] >= threshold) <=
                              sum(length//threshold for length in lengths))
        solver = cp_model.CpSolver()
        solver.parameters.max_time_in_seconds = seconds
        solver.parameters.num_search_workers = workers
        solver.parameters.random_seed = seed
        solver.parameters.repair_hint = True
        solver.parameters.hint_conflict_limit = 10000
        solver.parameters.stop_after_first_solution = True
        ts = time.monotonic()
        status = solver.solve(model)
        report = dict(mode=mode,status=solver.status_name(status),seconds=time.monotonic()-ts,
                      variables=len(model.proto.variables),constraints=len(model.proto.constraints))
        attempts.append(report)
        print("TARGET_ATTEMPT "+json.dumps(report), file=sys.stderr, flush=True)
        if status in (cp_model.OPTIMAL,cp_model.FEASIBLE):
            rows = []
            for (n,pid,d),(take,at,duration,_,_) in entries.items():
                if solver.boolean_value(take):
                    stamp = datetime.combine(days[d],datetime.min.time())+timedelta(minutes=STEP*solver.value(at))
                    rows.append(dict(patientNumber=n,procedureId=pid,startAt=stamp.strftime(STAMP),
                                     endAt=(stamp+timedelta(minutes=duration*STEP)).strftime(STAMP)))
            require(len(rows)==target,"wrong target count")
            rows.sort(key=lambda r:(r["startAt"],r["patientNumber"],r["procedureId"]))
            return dict(appointments=rows,optimizerStatus=solver.status_name(status),
                        scheduledCount=len(rows),unscheduledCount=demand-len(rows),
                        attempts=attempts,roomUpper=target,elapsed=time.monotonic()-began)
    return dict(appointments=hints,optimizerStatus="RETAINED",scheduledCount=len(hints),
                unscheduledCount=demand-len(hints),attempts=attempts,roomUpper=target,
                elapsed=time.monotonic()-began)


if __name__ == "__main__":
    try:
        result=solve(json.load(sys.stdin),int(os.environ["CLINIC_CP_TARGET_COUNT"]),
                     os.environ.get("CLINIC_CP_TARGET_MODES","room,patient,full").split(","),
                     float(os.environ.get("CLINIC_CP_TARGET_SECONDS","8")),
                     int(os.environ.get("CLINIC_CP_TARGET_WORKERS","2")),
                     int(os.environ.get("CLINIC_CP_TARGET_SEED","1")))
        print(json.dumps(result,ensure_ascii=False))
    except (ValueError,KeyError,TypeError,RuntimeError) as exc:
        print(f"target repair error: {exc}",file=sys.stderr)
        sys.exit(2)
