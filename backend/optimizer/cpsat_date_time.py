"""Experimental full-demand date/window master with exact daily subproblems.

The master selects dates and work windows only. Each day is then scheduled
with the original grid, room/patient exclusivity and medical ordering.
Only proven infeasible assumption cores become master cuts; timeout is not
a conflict. No reference schedule, external service, or clinical writes.
"""
from collections import defaultdict
from datetime import datetime, timedelta
import time

from ortools.sat.python import cp_model
from cpsat_course import clock, STAMP


def free_segments(lo, hi, blocks):
    cursor = lo
    result = []
    for a, z in sorted(blocks):
        a, z = max(lo, a), min(hi, z)
        if a >= z:
            continue
        if a > cursor:
            result.append((cursor, a))
        cursor = max(cursor, z)
    if cursor < hi:
        result.append((cursor, hi))
    return result


def links(model, group, plans, times=None, compact_single=False, stats=None):
    """Distinct prerequisite witnesses and (if times given) exact ordering."""
    for n, plan in plans.items():
        if plan["severity"] != "high":
            continue
        selected = {pid: v for (patient, pid), v in group.items() if patient == n}
        choices = {k: [v] for k, v in (plan.get("procedurePrerequisites") or {}).items()}
        # An empty alternatives list means there is no override; retain the
        # scalar prerequisite, matching the Go course validator.
        choices.update({k: v for k, v in (plan.get("procedurePrerequisiteAlternatives") or {}).items() if v})
        used = defaultdict(list)
        for target, options in choices.items():
            if target not in selected:
                continue
            if compact_single:
                available = [p for p in options if p in selected]
                if len(available) == 1:
                    # The old sole witness w obeys w == selected[target].
                    # Substitute the target literal everywhere, including
                    # the shared preparation capacity constraint below.
                    prep = available[0]
                    w = selected[target]
                    model.add_implication(w, selected[prep])
                    if times is not None:
                        a, duration, _ = times[n, prep]
                        b, _, _ = times[n, target]
                        model.add(a + duration <= b).only_enforce_if(w)
                    used[prep].append(w)
                    if stats is not None:
                        stats['witnesses'] += 1
                        stats['equalities'] += 1
                    continue
            witnesses = []
            for prep in options:
                if prep not in selected:
                    continue
                w = model.new_bool_var(f"pair_{n}_{target}_{prep}")
                model.add_implication(w, selected[prep])
                if times is not None:
                    a, duration, _ = times[n, prep]
                    b, _, _ = times[n, target]
                    model.add(a + duration <= b).only_enforce_if(w)
                used[prep].append(w)
                witnesses.append(w)
            model.add(sum(witnesses) == selected[target])
        for witnesses in used.values():
            if compact_single and len(witnesses) == 1:
                # A single Boolean can never exceed one.
                if stats is not None:
                    stats['singleCapacity'] += 1
                continue
            model.add(sum(witnesses) <= 1)


def solve_date_time(data, days, week, entries, domains, budget, workers):
    began = time.monotonic()
    deadline = began + budget
    plans = {p["patientNumber"]: p for p in data["plans"]}
    procedures = data["procedures"]
    # Fixed same-admission clinical sessions need explicit weekly and witness
    # accounting in the master. Refuse rather than weakening any rule.
    course = data.get("courseKey") or data["startDate"]
    existing = data.get("occupied") or []
    if data.get("searchHint") or any(s.get("patientNumber") in plans and
            s.get("sourcePlanDate", "") in ("", course) for s in existing):
        raise ValueError("date-time trial requires unhinted inputs without fixed patient sessions")
    master = cp_model.CpModel()
    take = {}
    windows = {}
    options = {}
    by_day = defaultdict(list)
    series = defaultdict(list)
    capacity = defaultdict(list)
    for d, day in enumerate(days):
        work = week[day.isoweekday()]
        if work["open"]:
            windows[d] = free_segments(clock(work["start"]), clock(work["end"]),
                      [(clock(b["start"]), clock(b["end"])) for b in work.get("breaks") or []])
    for key, entry in entries.items():
        n, pid, d = key
        duration = entry[2]
        room = procedures[pid].get("room", "").strip().casefold()
        v = master.new_bool_var(f"x_{n}_{pid}_{d}")
        take[key] = v
        series[n, pid].append((d, v))
        by_day[d].append(key)
        variants = []
        for w, (lo, hi) in enumerate(windows[d]):
            allowed = sorted(t for t in domains[key] if lo <= t and t + duration <= hi)
            if not allowed:
                continue
            opt = (n, pid, d, w)
            b = master.new_bool_var(f"w_{n}_{pid}_{d}_{w}")
            options[opt] = (b, allowed)
            variants.append(b)
            capacity[d, w, ("patient", n)].append((b, duration))
            if room:
                capacity[d, w, ("room", room)].append((b, duration))
        master.add(sum(variants) == v)
    for n, p in plans.items():
        for pid in p["procedureIds"]:
            choices = series[n, pid]
            proc = procedures[pid]
            master.add(sum(v for _, v in choices) == p["procedureCounts"][pid])
            for d, _ in choices:
                master.add(sum(v for i, v in choices if d <= i < d+7) <= (proc.get("defaultWeeklyCount") or 7))
                master.add(sum(v for i, v in choices if d <= i < d+max(1,proc["minIntervalDays"])) <= 1)
    for (d, w, resource), group in capacity.items():
        lo, hi = windows[d][w]
        blocks = []
        midnight = datetime.combine(days[d], datetime.min.time())
        for slot in existing:
            if slot.get("patientNumber") is not None:
                if resource[0] != "room" or slot.get("room", "").strip().casefold() != resource[1]:
                    continue
            a = int((datetime.fromisoformat(slot["startAt"])-midnight).total_seconds()/60)
            z = int((datetime.fromisoformat(slot["endAt"])-midnight).total_seconds()/60)
            blocks.append((a,z))
        lengths = [z-a for a,z in free_segments(lo,hi,blocks)]
        master.add(sum(v*duration for v,duration in group) <= sum(lengths))
        for threshold in set(duration for _,duration in group):
            master.add(sum(v for v,duration in group if duration>=threshold) <= sum(length//threshold for length in lengths))
    day_models = {}
    for d, keys in by_day.items():
        group = {(n,pid): take[n,pid,d] for n,pid,_ in keys}
        links(master,group,plans)
        daily = cp_model.CpModel()
        daily_group = {}
        times = {}
        resources = defaultdict(list)
        mapping = {}
        for n,pid,_ in keys:
            key = (n,pid,d)
            duration = entries[key][2]
            room = procedures[pid].get("room","").strip().casefold()
            present = daily.new_bool_var(f"x_{n}_{pid}")
            begin = daily.new_int_var_from_domain(cp_model.Domain.from_values(sorted(domains[key])),f"t_{n}_{pid}")
            daily_group[n,pid] = present
            times[n,pid] = (begin,duration,bool(procedures[pid].get("isRelaxing")))
            interval = daily.new_optional_fixed_size_interval_var(begin,duration,present,f"i_{n}_{pid}")
            resources["patient",n].append(interval)
            if room:
                resources["room",room].append(interval)
            variants = []
            for w in range(len(windows[d])):
                opt = (n,pid,d,w)
                if opt not in options:
                    continue
                b = daily.new_bool_var(f"w_{n}_{pid}_{w}")
                mapping[b.index] = (opt,b)
                variants.append(b)
                daily.add_linear_expression_in_domain(begin,cp_model.Domain.from_values(options[opt][1])).only_enforce_if(b)
            daily.add(sum(variants)==present)
        for group in resources.values():
            daily.add_no_overlap(group)
        for n,p in plans.items():
            if p["severity"] != "high":
                continue
            relax = [k for k,v in times.items() if k[0]==n and v[2]]
            normal = [k for k,v in times.items() if k[0]==n and not v[2]]
            for a in relax:
                for b in normal:
                    daily.add(times[a][0]+times[a][1] <= times[b][0]).only_enforce_if([daily_group[a],daily_group[b]])
                    for wa in range(len(windows[d])):
                        for wb in range(wa):
                            ka,kb=(*a,d,wa),(*b,d,wb)
                            if ka in options and kb in options:
                                master.add_at_most_one(options[ka][0],options[kb][0])
        links(daily,daily_group,plans,times)
        day_models[d] = (daily,mapping,times,daily_group)
    built = time.monotonic()
    solver = cp_model.CpSolver()
    solver.parameters.num_search_workers=workers
    solver.parameters.random_seed=1
    cache={}
    rounds,cuts=0,0
    while time.monotonic()<deadline:
        solver.parameters.max_time_in_seconds=max(0.001,deadline-time.monotonic())
        status=solver.solve(master)
        if status not in (cp_model.OPTIMAL,cp_model.FEASIBLE):
            raise RuntimeError(f"date-time master {solver.status_name(status)} rounds={rounds} cuts={cuts}")
        rounds+=1
        output=[]
        conflicts=0
        for d,(daily,mapping,times,present) in day_models.items():
            pattern=tuple(i for i,(opt,_) in mapping.items() if solver.boolean_value(options[opt][0]))
            cache_key=(d,pattern)
            if cache_key in cache:
                output.extend(cache[cache_key])
                continue
            remaining=deadline-time.monotonic()
            if remaining<=0:
                raise RuntimeError(f"date-time deadline rounds={rounds} cuts={cuts}")
            chosen=set(pattern)
            daily.clear_assumptions()
            daily.add_assumptions([b if i in chosen else b.Not() for i,(_,b) in mapping.items()])
            sub=cp_model.CpSolver()
            sub.parameters.num_search_workers=1
            sub.parameters.max_time_in_seconds=min(1.5,remaining)
            substatus=sub.solve(daily)
            if substatus==cp_model.INFEASIBLE:
                core=sub.sufficient_assumptions_for_infeasibility()
                if not core:
                    raise RuntimeError("infeasible daily base model")
                literals=[]
                for idx in core:
                    opt,_=mapping[idx if idx>=0 else -idx-1]
                    var=options[opt][0]
                    literals.append(var if idx>=0 else var.Not())
                master.add_bool_or([lit.Not() for lit in literals])
                cuts+=1
                conflicts+=1
                continue
            if substatus not in (cp_model.OPTIMAL,cp_model.FEASIBLE):
                raise RuntimeError(f"date-time day {d} {sub.status_name(substatus)} rounds={rounds} cuts={cuts}")
            rows=[]
            for (n,pid),v in present.items():
                if sub.boolean_value(v):
                    a,duration,_=times[n,pid]
                    stamp=datetime.combine(days[d],datetime.min.time())+timedelta(minutes=sub.value(a))
                    rows.append({"patientNumber":n,"procedureId":pid,"startAt":stamp.strftime(STAMP),"endAt":(stamp+timedelta(minutes=duration)).strftime(STAMP)})
            cache[cache_key]=rows
            output.extend(rows)
        if not conflicts:
            output.sort(key=lambda r:(r["startAt"],r["patientNumber"],r["procedureId"]))
            expected=sum(p["procedureCounts"][pid] for p in plans.values() for pid in p["procedureIds"])
            if len(output)!=expected:
                raise RuntimeError("date-time output count mismatch")
            return {"appointments":output,"scheduledCount":expected,"unscheduledCount":0,
                    "optimizerStatus":"FEASIBLE","fullStatus":"FEASIBLE","searchPhase":"date-time",
                    "modelSeconds":built-began,"solveSeconds":time.monotonic()-built,
                    "bestObjectiveBound":expected,"dateRounds":rounds,"dateCuts":cuts}
    raise RuntimeError(f"date-time deadline rounds={rounds} cuts={cuts}")
