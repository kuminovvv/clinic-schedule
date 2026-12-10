"""Fixed-cardinality max-min patient fairness for configured course schedules.

The primary objective orders exact completion fractions, not rounded percentages.
An incumbent-slot neighborhood preserves the room/time inventory but can assign
each slot to a different eligible patient. Full mode allows all legal starts.
Neither mode changes any prescription, admission, absence or clinical rule.
"""
from collections import Counter, defaultdict
from datetime import datetime, timedelta
from fractions import Fraction
import json
import os
import sys
import time

from ortools.sat.python import cp_model
from cpsat_grid_exact import validated_input, workday_origins, require, STAMP
from cpsat_patient_bound import maximal_patterns, add_patterns


def ratios(counts, demands):
    return tuple(sorted(Fraction(counts[n], demand) for n, demand in demands.items()))


def ratio_scale(demands):
    # Distinct fractions with denominators <= D differ by at least 1/D².
    # Flooring at scale > D² therefore preserves their strict ordering.
    return max(demands.values()) ** 2 + 1


def legal_domains(data, days, work, durations, busy, absences, step):
    procs = data["procedures"]
    domains = {}
    for p in data["plans"]:
        n = p["patientNumber"]
        offset = p.get("startOffset", 0)
        for pid in p["procedureIds"]:
            dur, room = durations[pid], procs[pid].get("room", "") or ""
            for d in range(offset, offset + p["stayDays"]):
                if absences.get(str(n), {}).get(days[d].isoformat()):
                    continue
                starts = [t for lo, hi in work[days[d].isoweekday()]
                          for t in range(lo, hi-dur+1)
                          if all(t*step >= z or (t+dur)*step <= a
                                 for a,z in (busy.get((room,d), []) if room else []) + busy.get(("",d), []))]
                if starts:
                    domains[n,pid,d] = starts
    return domains


def valid_patient(n, entries, plans, procs, durations, domains):
    """Independent local check used only to generate a legal transfer hint."""
    p = plans[n]
    series, daily = defaultdict(list), defaultdict(list)
    for pid,d,t in entries:
        if t not in domains.get((n,pid,d), ()):
            return False
        series[pid].append(d)
        daily[d].append((t,t+durations[pid],pid))
    for pid, dates in series.items():
        proc = procs[pid]
        dates.sort()
        if len(dates)>p["procedureCounts"][pid]:
            return False
        for i,d in enumerate(dates):
            if i and d-dates[i-1]<proc["minIntervalDays"]:
                return False
            limit=proc["defaultWeeklyCount"]
            if i>=limit and d-dates[i-limit]<7:
                return False
    for group in daily.values():
        group.sort()
        if any(a[1]>b[0] for a,b in zip(group,group[1:])):
            return False
        if p["severity"]=="high":
            normal=False
            for _,_,pid in group:
                if procs[pid]["isRelaxing"]:
                    if normal: return False
                else:
                    normal=True
            used=Counter()
            present={pid for _,_,pid in group}
            for target,prep in (p.get("procedurePrerequisites") or {}).items():
                if target in present:
                    used[prep]+=1
                    if prep not in present or used[prep]>1:
                        return False
    return True


def transfer_hint(hint, demands, plans, procs, durations, domains, budget=2):
    """Greedy lexicographic balancing using exact existing room slots.

    This can only reassign an appointment, never remove it. Both affected
    patients are checked completely. It is a hint, not an optimality proof.
    """
    deadline=time.monotonic()+budget
    by_patient=defaultdict(set)
    for (n,pid,d),t in hint.items():
        by_patient[n].add((pid,d,t))
    for n in demands:
        require(valid_patient(n,list(by_patient[n]),plans,procs,durations,domains),
                "incumbent fails local patient check")
    moves=0
    while time.monotonic()<deadline:
        counts=Counter({n:len(by_patient[n]) for n in demands})
        baseline=ratios(counts,demands)
        possible=[]
        for recipient in sorted(demands,key=lambda n:Fraction(counts[n],demands[n])):
            for donor in sorted(demands,key=lambda n:-Fraction(counts[n],demands[n])):
                if donor==recipient or counts[recipient]>=demands[recipient]:
                    continue
                changed=counts.copy()
                changed[recipient]+=1
                changed[donor]-=1
                score=ratios(changed,demands)
                if score>baseline:
                    possible.append((score,recipient,donor))
        possible.sort(reverse=True)
        found=False
        for _,recipient,donor in possible:
            if time.monotonic()>=deadline: break
            recipient_entries=by_patient[recipient]
            recipient_counts=Counter(pid for pid,_,_ in recipient_entries)
            for slot in sorted(by_patient[donor]):
                pid,d,t=slot
                if (pid not in plans[recipient]["procedureCounts"] or
                    recipient_counts[pid]>=plans[recipient]["procedureCounts"][pid] or
                    t not in domains.get((recipient,pid,d), ()) or
                    any(pp==pid and dd==d for pp,dd,_ in recipient_entries)):
                    continue
                new_recipient=recipient_entries | {slot}
                new_donor=by_patient[donor]-{slot}
                if (valid_patient(recipient,list(new_recipient),plans,procs,durations,domains)
                        and valid_patient(donor,list(new_donor),plans,procs,durations,domains)):
                    by_patient[recipient]=new_recipient
                    by_patient[donor]=new_donor
                    moves+=1
                    found=True
                    break
            if found: break
        if not found: break
    return {(n,pid,d):t for n,entries in by_patient.items() for pid,d,t in entries},moves


def solve(data, modes=("slots","full"), seconds=20, workers=1, seed=1, concentration=False):
    began=time.monotonic()
    original=dict(data,searchHint=None)
    step=int(os.environ.get("CLINIC_CP_TIME_UNIT_MINUTES") or
             data.get("settings",{}).get("timeStepMinutes") or 10)
    days,work,durations,busy,absences,demand=validated_input(
        original,step,workday_relative_grid=True)
    origins=workday_origins(original)
    require(0<seconds<=60 and 1<=workers<=2 and 0<=seed<=2147483647,"invalid fairness budget")
    require(modes and all(m in ("slots","full") for m in modes),"invalid fairness modes")
    plans={p["patientNumber"]:p for p in data["plans"]}
    procs=data["procedures"]
    demands={n:sum(p["procedureCounts"].values()) for n,p in plans.items()}
    scale=ratio_scale(demands)
    domains=legal_domains(data,days,work,durations,busy,absences,step)
    hint={}
    inventory=defaultdict(list)
    for row in data.get("searchHint") or []:
        a,z=datetime.fromisoformat(row["startAt"]),datetime.fromisoformat(row["endAt"])
        n,pid=row["patientNumber"],row["procedureId"]
        d=(a.date()-days[0]).days
        origin=origins[days[d].isoweekday()]
        relative_minute=a.hour*60+a.minute-origin
        t=relative_minute//step
        key=(n,pid,d)
        require(a.second==a.microsecond==z.second==z.microsecond==0 and
                relative_minute>=0 and relative_minute%step==0 and
                z-a==timedelta(minutes=durations[pid]*step)
                and key not in hint and t in domains.get(key,()),"invalid incumbent grid slot")
        hint[key]=t
        inventory[pid,d].append(t)
    total=len(hint)
    require(0<total<=demand and total==len(data["searchHint"]),"invalid fixed cardinality")
    # Verify immutable inventory has no room overlaps; subsequent transfers
    # do not change the set of intervals in any room.
    room_inventory=defaultdict(list)
    for (n,pid,d),t in hint.items():
        room = procs[pid].get("room", "") or ""
        if room:
            room_inventory[room,d].append((t,t+durations[pid]))
    for intervals in room_inventory.values():
        intervals.sort()
        require(all(a[1]<=b[0] for a,b in zip(intervals,intervals[1:])),"incumbent room overlap")
    original_counts=Counter(n for n,_,_ in hint)
    before=ratios(original_counts,demands)[0]
    greedy_seconds=float(os.environ.get("CLINIC_CP_FAIR_GREEDY_SECONDS","2"))
    require(0<greedy_seconds<=60,"invalid fairness greedy budget")
    greedy_only=os.environ.get("CLINIC_CP_FAIR_GREEDY_ONLY")=="1"
    best,moves=transfer_hint(hint,demands,plans,procs,durations,domains,budget=greedy_seconds)
    best_ratio=ratios(Counter(n for n,_,_ in best),demands)[0]
    attempts=[]
    print(f"FAIR_HINT before={before} after={best_ratio} transfers={moves} total={total}",file=sys.stderr,flush=True)
    stop_at_arithmetic = os.environ.get("CLINIC_CP_FAIR_STOP_AT_ARITHMETIC") == "1" and not concentration
    for mode in (() if greedy_only else modes):
        if stop_at_arithmetic:
            strictly_better = sum(best_ratio.numerator*d//best_ratio.denominator+1 for d in demands.values())
            if strictly_better > total:
                print(f"FAIR_ARITHMETIC attained={best_ratio} strictly_better_requires={strictly_better} total={total}",file=sys.stderr,flush=True)
                break
        built=time.monotonic()
        model=cp_model.CpModel()
        entries={}
        by_patient,by_room,by_day=defaultdict(list),defaultdict(list),defaultdict(list)
        series=defaultdict(dict)
        for key,allowed in domains.items():
            n,pid,d=key
            if mode=="slots":
                allowed=sorted(set(allowed)&set(inventory[pid,d]))
                if not allowed: continue
            x=model.new_bool_var(f"x_{n}_{pid}_{d}")
            start=model.new_int_var_from_domain(cp_model.Domain.from_values(allowed),f"t_{n}_{pid}_{d}")
            dur=durations[pid]
            interval=model.new_optional_fixed_size_interval_var(start,dur,x,f"i_{n}_{pid}_{d}")
            e=(x,start,dur,interval,allowed)
            entries[key]=e
            by_patient[n].append(x)
            room=procs[pid].get("room", "") or ""
            if room:
                by_room[room,d].append(e)
            by_day[n,d].append((key,e))
            series[n,pid][d]=x
            model.add_hint(x,int(key in best))
            model.add_hint(start,best.get(key,allowed[0]))
        require(set(best)<=entries.keys() and all(best[k] in entries[k][4] for k in best),
                "fairness model lost incumbent")
        for n,p in plans.items():
            for pid in p["procedureIds"]:
                group=series[n,pid]
                model.add(sum(group.values())<=p["procedureCounts"][pid])
                proc=procs[pid]
                for d in group:
                    for length,limit in ((7,proc["defaultWeeklyCount"]),(proc["minIntervalDays"],1)):
                        relevant=[v for i,v in group.items() if d<=i<d+length]
                        if len(relevant)>limit: model.add(sum(relevant)<=limit)
        patterns={}
        for (n,d),items in by_day.items():
            p=plans[n]
            group=[e for _,e in items]
            model.add_no_overlap([e[3] for e in group])
            lengths=[hi-lo for lo,hi in work[days[d].isoweekday()]]
            model.add(sum(e[0]*e[2] for e in group)<=sum(lengths))
            for threshold in {e[2] for e in group}:
                model.add(sum(e[0] for e in group if e[2]>=threshold)<=sum(l//threshold for l in lengths))
            if p["severity"]=="high":
                used=defaultdict(list)
                for key,e in items:
                    if procs[key[1]]["isRelaxing"]:
                        for other,b in items:
                            if not procs[other[1]]["isRelaxing"]:
                                model.add(e[1]+e[2]<=b[1]).only_enforce_if([e[0],b[0]])
                for target,prep in (p.get("procedurePrerequisites") or {}).items():
                    entry=entries.get((n,target,d))
                    if entry: used[prep].append(entry[0])
                for prep,targets in used.items():
                    pe=entries.get((n,prep,d))
                    model.add(sum(targets)<=(pe[0] if pe else 0))
            # Safe single-patient feasible-subset patterns. Slot mode uses
            # isolated exact start runs, not a continuous hull of the slots.
            windows=[]
            relax=0
            ds=tuple(e[2] for e in group)
            for i,(key,e) in enumerate(items):
                runs=[]
                lo=prev=e[4][0]
                for t in e[4][1:]:
                    if t!=prev+1:
                        runs.append((lo,prev+e[2]))
                        lo=t
                    prev=t
                runs.append((lo,prev+e[2]))
                windows.append(tuple(runs))
                if p["severity"]=="high" and procs[key[1]]["isRelaxing"]:
                    relax|=1<<i
            cache_key=tuple(windows),ds,relax
            if cache_key not in patterns:
                patterns[cache_key]=maximal_patterns(*cache_key)
            pats=patterns[cache_key]
            if len(pats)>1 or pats[0]!=(1<<len(group))-1:
                add_patterns(model,[e[0] for e in group],pats,f"fair_{n}_{d}")
        for (room,d),group in by_room.items():
            model.add_no_overlap([e[3] for e in group])
            lengths=[]
            for lo,hi in work[days[d].isoweekday()]:
                length=0
                for tick in range(lo,hi):
                    if any(tick*step<z and (tick+1)*step>a
                           for a,z in busy.get((room,d), []) + busy.get(("",d), [])):
                        if length: lengths.append(length)
                        length=0
                    else: length+=1
                if length: lengths.append(length)
            model.add(sum(e[0]*e[2] for e in group)<=sum(lengths))
            for threshold in {e[2] for e in group}:
                model.add(sum(e[0] for e in group if e[2]>=threshold)<=sum(l//threshold for l in lengths))
        model.add(sum(e[0] for e in entries.values())==total)
        # Slot mode preserves each series' existing room slot inventory:
        # nonoverlap plus equal global total implies every original slot is used.
        # Explicit per-procedure/day counts greatly strengthen propagation.
        if mode=="slots":
            for (pid,d),starts in inventory.items():
                if starts:
                    model.add(sum(series[n,pid][d] for n in plans if d in series[n,pid])==len(starts))
        min_ratio=model.new_int_var(0,scale,"min_ratio")
        counts={}
        best_counts=Counter(n for n,_,_ in best)
        lower=(best_ratio.numerator*scale)//best_ratio.denominator
        model.add(min_ratio>=lower)
        model.add_hint(min_ratio,lower)
        squares=[]
        for n,required in demands.items():
            count=model.new_int_var(0,required,f"count_{n}")
            model.add(count==sum(by_patient[n]))
            model.add(count*scale>=min_ratio*required)
            model.add_hint(count,best_counts[n])
            counts[n]=count
            if concentration:
                deficit=model.new_int_var(0,required,f"deficit_{n}")
                sq=model.new_int_var(0,required**2,f"sq_{n}")
                model.add(deficit==required-count)
                model.add_element(deficit,[i*i for i in range(required+1)],sq)
                model.add_hint(deficit,required-best_counts[n])
                model.add_hint(sq,(required-best_counts[n])**2)
                squares.append(sq)
        # One exact-ratio rank step always outweighs every possible secondary
        # difference. Secondary concentration is raw squared missing sessions.
        weight=1+sum(v*v for v in demands.values()) if concentration else 1
        model.maximize(weight*min_ratio-sum(squares))
        solver=cp_model.CpSolver()
        solver.parameters.max_time_in_seconds=seconds
        solver.parameters.num_search_workers=workers
        solver.parameters.random_seed=seed
        solver.parameters.linearization_level=2
        started=time.monotonic()
        st=solver.solve(model)
        report=dict(mode=mode,status=solver.status_name(st),modelSeconds=started-built,
                    solveSeconds=time.monotonic()-started,variables=len(model.proto.variables))
        if st in (cp_model.OPTIMAL,cp_model.FEASIBLE):
            candidate={k:solver.value(e[1]) for k,e in entries.items() if solver.boolean_value(e[0])}
            require(len(candidate)==total,"fairness changed total")
            cc=Counter(n for n,_,_ in candidate)
            candidate_ratio=ratios(cc,demands)[0]
            report.update(worstNumerator=candidate_ratio.numerator,worstDenominator=candidate_ratio.denominator,
                          objectiveValue=solver.objective_value,bestObjectiveBound=solver.best_objective_bound)
            def concentration_score(counts):
                return sum((demands[n]-counts[n])**2 for n in demands)
            if (candidate_ratio>best_ratio or
                (concentration and candidate_ratio==best_ratio and
                 concentration_score(cc)<concentration_score(best_counts))):
                best,best_ratio=candidate,candidate_ratio
        attempts.append(report)
        print("FAIR_ATTEMPT "+json.dumps(report),file=sys.stderr,flush=True)
        if mode=="full" and st==cp_model.OPTIMAL:
            break
    accepted=best_ratio>before
    selected=best if accepted else hint
    rows=[]
    for (n,pid,d),t in selected.items():
        a=datetime.combine(days[d],datetime.min.time())+timedelta(
            minutes=origins[days[d].isoweekday()]+t*step)
        rows.append(dict(patientNumber=n,procedureId=pid,startAt=a.strftime(STAMP),
                         endAt=(a+timedelta(minutes=durations[pid]*step)).strftime(STAMP)))
    rows.sort(key=lambda r:(r["startAt"],r["patientNumber"],r["procedureId"]))
    return dict(appointments=rows,scheduledCount=total,unscheduledCount=demand-total,
                optimizerStatus="IMPROVED" if accepted else "RETAINED",attempts=attempts,
                greedyTransfers=moves,elapsed=time.monotonic()-began,
                beforeWorst=str(before),afterWorst=str(best_ratio if accepted else before))


if __name__=="__main__":
    try:
        out=solve(json.load(sys.stdin),os.environ.get("CLINIC_CP_FAIR_MODES","slots,full").split(","),
                  float(os.environ.get("CLINIC_CP_FAIR_SECONDS","20")),
                  int(os.environ.get("CLINIC_CP_FAIR_WORKERS","1")),
                  int(os.environ.get("CLINIC_CP_FAIR_SEED","1")),
                  os.environ.get("CLINIC_CP_FAIR_CONCENTRATION")=="1")
        print(json.dumps(out,ensure_ascii=False))
    except (ValueError,KeyError,TypeError,RuntimeError) as exc:
        print(f"fairness error: {exc}",file=sys.stderr)
        sys.exit(2)
