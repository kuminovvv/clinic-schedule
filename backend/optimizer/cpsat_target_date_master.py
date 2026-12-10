"""Target date/window master with exact daily scheduling and sound core cuts."""
import time
from collections import defaultdict
from datetime import datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_grid_exact import require, STEP, STAMP
from cpsat_patient_bound import maximal_patterns


def date_target(data, days, work, durations, busy, absences, caps, hint, target,
                seconds, workers, seed):
    began = time.monotonic()
    deadline = began + seconds
    procs = data["procedures"]
    plans = {p["patientNumber"]: p for p in data["plans"]}
    model = cp_model.CpModel()
    y, choices, allowed, by_window = {}, {}, {}, defaultdict(list)
    pd, capacity, room_vars = defaultdict(list), defaultdict(list), defaultdict(list)
    hinted_windows = {}
    for key,t in hint.items():
        for w,(lo,hi) in enumerate(work[days[key[2]].isoweekday()]):
            if lo <= t and t + durations[key[1]] <= hi:
                hinted_windows[key] = w
                break
    require(len(hinted_windows) == len(hint), "hint outside work windows")
    room_demand = defaultdict(int)
    for n,p in plans.items():
        for pid in p["procedureIds"]:
            room_demand[procs[pid]["room"]] += p["procedureCounts"][pid]
            series = {}
            room, duration = procs[pid]["room"], durations[pid]
            for d in range(p.get("startOffset",0), p.get("startOffset",0)+p["stayDays"]):
                if absences.get(str(n),{}).get(days[d].isoformat()):
                    continue
                key = n,pid,d
                variants = []
                for w,(lo,hi) in enumerate(work[days[d].isoweekday()]):
                    domain = [t for t in range(lo, hi-duration+1)
                              if all(t*STEP >= z or (t+duration)*STEP <= a for a,z in busy[room,d])]
                    if not domain:
                        continue
                    opt = (*key,w)
                    v = model.new_bool_var(f"w_{n}_{pid}_{d}_{w}")
                    allowed[opt] = domain
                    choices[opt] = v
                    variants.append(v)
                    capacity[d,w,"p",n].append((v,duration))
                    capacity[d,w,"r",room].append((v,duration))
                    by_window[d,w].append(opt)
                    model.add_hint(v,int(hinted_windows.get(key)==w))
                if variants:
                    v = model.new_bool_var(f"d_{n}_{pid}_{d}")
                    model.add(sum(variants)==v)
                    y[key] = v
                    series[d] = v
                    pd[n,d].append(key)
                    room_vars[room].append(v)
                    model.add_hint(v,int(key in hint))
            model.add(sum(series.values()) <= p["procedureCounts"][pid])
            for d in series:
                for length,limit in ((7,procs[pid]["defaultWeeklyCount"]),(procs[pid]["minIntervalDays"],1)):
                    window = [v for i,v in series.items() if d<=i<d+length]
                    if len(window)>limit:
                        model.add(sum(window)<=limit)
    require(set(hint)<=y.keys(),"hint missing from master")
    for room,cap in caps.items():
        model.add(sum(room_vars[room])==cap)
    model.add(sum(y.values())==target)
    # Explicit equality for every series of a room with no shortage.
    for n,p in plans.items():
        for pid in p["procedureIds"]:
            room=procs[pid]["room"]
            if caps[room]==room_demand[room]:
                model.add(sum(v for (nn,pp,d),v in y.items() if nn==n and pp==pid)==p["procedureCounts"][pid])
    for (d,w,kind,res),group in capacity.items():
        lo,hi=work[days[d].isoweekday()][w]
        lengths=[]
        size=0
        for t in range(lo,hi):
            blocked=kind=="r" and any(t*STEP<z and (t+1)*STEP>a for a,z in busy[res,d])
            if blocked:
                if size: lengths.append(size)
                size=0
            else:
                size+=1
        if size: lengths.append(size)
        model.add(sum(v*dur for v,dur in group)<=sum(lengths))
        for threshold in {dur for _,dur in group}:
            model.add(sum(v for v,dur in group if dur>=threshold)<=sum(l//threshold for l in lengths))
    # Maximal patient-day patterns, calculated with exact legal grid starts.
    # For each selected subset the earliest-finish dynamic program is exact
    # for one patient; room collisions with other patients are handled below.
    pattern_cache={}
    for (n,d),keys in pd.items():
        plan=plans[n]
        if plan["severity"]=="high":
            uses=defaultdict(list)
            for target_pid,prep in (plan.get("procedurePrerequisites") or {}).items():
                if (n,target_pid,d) in y:
                    uses[prep].append(y[n,target_pid,d])
            for prep,vs in uses.items():
                model.add(sum(vs)<=y.get((n,prep,d),0))
            for a in keys:
                if not procs[a[1]]["isRelaxing"]: continue
                for b in keys:
                    if procs[b[1]]["isRelaxing"]: continue
                    if (*a,1) in choices and (*b,0) in choices:
                        model.add_at_most_one(choices[*a,1],choices[*b,0])
        # Full-day pattern selectors encode feasible subsets of procedure IDs.
        windows=[]
        ds=tuple(durations[k[1]] for k in keys)
        mask=0
        for i,k in enumerate(keys):
            runs=[]
            for w in range(2):
                domain=allowed.get((*k,w),[])
                if domain:
                    a=prev=domain[0]
                    for t in domain[1:]:
                        if t!=prev+1:
                            runs.append((a,prev+ds[i]))
                            a=t
                        prev=t
                    runs.append((a,prev+ds[i]))
            windows.append(tuple(runs))
            if plan["severity"]=="high" and procs[k[1]]["isRelaxing"]:
                mask|=1<<i
        cache_key=(tuple(windows),ds,mask)
        if cache_key not in pattern_cache:
            pattern_cache[cache_key]=maximal_patterns(*cache_key)
        pats=pattern_cache[cache_key]
        # Only add selectors where the full set is not feasible.
        if len(pats)>1 or pats[0]!=(1<<len(keys))-1:
            sel=[model.new_bool_var(f"pat_{n}_{d}_{p}") for p in pats]
            model.add_exactly_one(sel)
            for i,k in enumerate(keys):
                model.add(y[k]<=sum(v for p,v in zip(pats,sel) if p&(1<<i)))

    # Each window is an exact subproblem. Across-window relaxing order and
    # same-day prerequisites already hold in the master. A negative core
    # literal is unnecessary: removing any selected appointment preserves
    # this window's resource/order feasibility (no prep constraints here).
    # Positive assumptions alone therefore yield sound subset conflict cuts.
    daily={}
    for dw,opts in by_window.items():
        sub=cp_model.CpModel()
        sv,starts,resources= {},{},defaultdict(list)
        for opt in opts:
            n,pid,d,w=opt
            v=sub.new_bool_var(f"x_{n}_{pid}")
            t=sub.new_int_var_from_domain(cp_model.Domain.from_values(allowed[opt]),f"t_{n}_{pid}")
            interval=sub.new_optional_fixed_size_interval_var(t,durations[pid],v,f"i_{n}_{pid}")
            sv[opt]=v
            starts[opt]=t
            resources["p",n].append(interval)
            resources["r",procs[pid]["room"]].append(interval)
            sub.add_hint(t,hint.get(opt[:3],allowed[opt][0]) if hinted_windows.get(opt[:3])==w else allowed[opt][0])
        for group in resources.values():
            sub.add_no_overlap(group)
        for a in opts:
            if plans[a[0]]["severity"]!="high" or not procs[a[1]]["isRelaxing"]: continue
            for b in opts:
                if a[0]==b[0] and not procs[b[1]]["isRelaxing"]:
                    sub.add(starts[a]+durations[a[1]]<=starts[b]).only_enforce_if([sv[a],sv[b]])
        daily[dw]=(sub,sv,starts)
    # Preserve dates strongly and work windows secondarily. The objective
    # never excludes a target candidate; INFEASIBLE remains global.
    model.maximize(4*sum(y[k] for k in hint)+sum(choices[(*k,w)] for k,w in hinted_windows.items()))
    cache={}
    for dw,opts in by_window.items():
        old=tuple(opt for opt in opts if hinted_windows.get(opt[:3])==opt[3])
        cache[dw,old]=[(opt,hint[opt[:3]]) for opt in old]
    attempts=[]
    rounds=cuts=0
    last="UNKNOWN"
    while time.monotonic()<deadline:
        remaining=deadline-time.monotonic()
        solver=cp_model.CpSolver()
        solver.parameters.max_time_in_seconds=min(8,remaining)
        solver.parameters.num_search_workers=workers
        solver.parameters.random_seed=seed+rounds
        solver.parameters.repair_hint=True
        solver.parameters.hint_conflict_limit=10000
        status=solver.solve(model)
        last=solver.status_name(status)
        if status==cp_model.INFEASIBLE:
            break
        if status not in (cp_model.OPTIMAL,cp_model.FEASIBLE):
            rounds+=1
            continue
        rounds+=1
        rows=[]
        conflicts=0
        for dw,opts in by_window.items():
            pattern=tuple(opt for opt in opts if solver.boolean_value(choices[opt]))
            ck=(dw,pattern)
            if ck in cache:
                rows.extend(cache[ck])
                continue
            remaining=deadline-time.monotonic()
            if remaining<=0:
                last="UNKNOWN"
                break
            sub,sv,starts=daily[dw]
            sub.clear_assumptions()
            sub.add_assumptions([sv[o] for o in pattern])
            # Unselected options remain free in the model, but setting them
            # false always preserves selected-window feasibility. Only emit
            # selected appointments and never infer a cut on timeout.
            check=cp_model.CpSolver()
            check.parameters.num_search_workers=1
            check.parameters.max_time_in_seconds=min(1.5,remaining)
            st=check.solve(sub)
            if st==cp_model.INFEASIBLE:
                index={v.index:o for o,v in sv.items()}
                core=check.sufficient_assumptions_for_infeasibility()
                require(core and all(i in index for i in core),"invalid daily core")
                model.add_bool_or([~choices[index[i]] for i in core])
                cuts+=1
                conflicts+=1
            elif st in (cp_model.OPTIMAL,cp_model.FEASIBLE):
                result=[(o,check.value(starts[o])) for o in pattern]
                cache[ck]=result
                rows.extend(result)
            else:
                conflicts+=1
        print(f"DATE_TARGET round={rounds} master={last} cuts={cuts} conflicts={conflicts} checked={len(rows)} elapsed={time.monotonic()-began:.2f}",flush=True,file=__import__("sys").stderr)
        if not conflicts and len(rows)==target:
            output=[]
            for (n,pid,d,w),t in rows:
                stamp=datetime.combine(days[d],datetime.min.time())+timedelta(minutes=t*STEP)
                output.append(dict(patientNumber=n,procedureId=pid,startAt=stamp.strftime(STAMP),
                    endAt=(stamp+timedelta(minutes=durations[pid]*STEP)).strftime(STAMP)))
            output.sort(key=lambda r:(r["startAt"],r["patientNumber"],r["procedureId"]))
            return output,dict(mode="date-master",status="FEASIBLE",rounds=rounds,cuts=cuts,seconds=time.monotonic()-began)
    return None,dict(mode="date-master",status="INFEASIBLE" if last=="INFEASIBLE" else "UNKNOWN",rounds=rounds,cuts=cuts,seconds=time.monotonic()-began)
