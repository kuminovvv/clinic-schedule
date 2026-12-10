"""Experimental focused exact-interval repair for a validated incumbent.

All dates outside the selected neighborhood are frozen. The model retains
series demand, rolling weekly limits, min spacing, patient/room disjointness
and all same-day clinical ordering. No restricted result is a global proof.
This diagnostic requires no external blocks; the caller audits the result.
"""
import json
import os
import sys
import time
from collections import Counter, defaultdict
from datetime import datetime, timedelta

from ortools.sat.python import cp_model
from cpsat_grid_exact import validated_input, require, STEP, STAMP


def repair(data, seconds=85):
    began = time.monotonic()
    deadline = began + seconds
    original = dict(data, searchHint=None)
    days, work, durations, busy, absences, demand = validated_input(original)
    require(not original.get("occupied"), "local diagnostic currently requires no external blocks")
    procs = data["procedures"]
    plans = {p["patientNumber"]: p for p in data["plans"]}
    required = {(n,pid): p["procedureCounts"][pid] for n,p in plans.items()
                for pid in p["procedureIds"]}
    domain = {}
    for (n,pid), count in required.items():
        p = plans[n]
        for d in range(p.get("startOffset",0), p.get("startOffset",0)+p["stayDays"]):
            if absences.get(str(n),{}).get(days[d].isoformat()):
                continue
            allowed = [t for lo,hi in work[days[d].isoweekday()]
                       for t in range(lo,hi-durations[pid]+1)]
            if allowed:
                domain[n,pid,d] = allowed
    incumbent = {}
    for row in data["searchHint"]:
        stamp = datetime.fromisoformat(row["startAt"])
        d = (stamp.date()-days[0]).days
        minute = stamp.hour*60+stamp.minute
        k = row["patientNumber"],row["procedureId"],d
        require(k not in incumbent and minute%STEP==0 and minute//STEP in domain[k]
                and datetime.fromisoformat(row["endAt"])-stamp==timedelta(minutes=durations[k[1]]*STEP),
                "incumbent not representable")
        incumbent[k] = minute//STEP
    initial = len(incumbent)
    require(0 < initial < demand, "focused repair requires an incomplete incumbent")
    # These conservative per-procedure caps are derived from the current
    # prescription and used only for ranking candidate dates. There are no
    # hard-coded procedure catalogs, benchmark quotas or patient IDs.
    quotas = Counter()
    for (_, pid), count in required.items():
        quotas[pid] += count
    reports = []
    tried = set()

    def rank_dates():
        counts = Counter((n,pid) for n,pid,d in incumbent)
        by_room = Counter(pid for n,pid,d in incumbent)
        by_date = Counter((pid,d) for n,pid,d in incumbent)
        patient_load = Counter()
        series_dates = defaultdict(list)
        for n,pid,d in incumbent:
            patient_load[n,d] += durations[pid]
            series_dates[n,pid].append(d)
        score = defaultdict(float)
        for (n,pid,d), allowed in domain.items():
            if (n,pid,d) in incumbent or counts[n,pid] >= required[n,pid]:
                continue
            gap = quotas[pid]-by_room[pid]
            if gap <= 0:
                continue
            dur = durations[pid]
            lengths = [hi-lo for lo,hi in work[days[d].isoweekday()]]
            if by_date[pid,d] >= sum(length//dur for length in lengths):
                continue
            ds = series_dates[n,pid]
            spacing = procs[pid]["minIntervalDays"]
            limit = procs[pid]["defaultWeeklyCount"]
            conflict = any(abs(d-z)<spacing for z in ds) or any(
                sum(a<=z<a+7 for z in ds)>=limit for a in range(d-6,d+1))
            # Favor room gaps with feasible new series dates, but retain
            # nearby dates where exchanging an existing session may help.
            spare = sum(lengths)-patient_load[n,d]
            score[d] += gap*(1 if not conflict else .15)*(1 if spare>=dur else .35)
        return score

    def try_scope(release, budget):
        nonlocal incumbent
        model = cp_model.CpModel()
        frozen = {k:t for k,t in incumbent.items() if k[2] not in release}
        local = {k:t for k,t in incumbent.items() if k[2] in release}
        fixed_counts = Counter((n,pid) for n,pid,d in frozen)
        fixed_days = defaultdict(list)
        for n,pid,d in frozen:
            fixed_days[n,pid].append(d)
        entries = {}
        by_series = defaultdict(dict)
        by_patient_day = defaultdict(list)
        by_room_day = defaultdict(list)
        for k, allowed in domain.items():
            n,pid,d = k
            if d not in release or fixed_counts[n,pid]>=required[n,pid]:
                continue
            proc = procs[pid]
            ds = fixed_days[n,pid]
            if any(abs(d-z)<proc["minIntervalDays"] for z in ds) or any(
                    sum(a<=z<a+7 for z in ds)>=proc["defaultWeeklyCount"]
                    for a in range(d-6,d+1)):
                continue
            take = model.new_bool_var(f"x_{n}_{pid}_{d}")
            at = model.new_int_var_from_domain(cp_model.Domain.from_values(allowed), f"t_{n}_{pid}_{d}")
            iv = model.new_optional_fixed_size_interval_var(at,durations[pid],take,f"i_{n}_{pid}_{d}")
            entries[k] = take,at,iv
            by_series[n,pid][d] = take
            by_patient_day[n,d].append(k)
            by_room_day[proc["room"],d].append(k)
            model.add_hint(take,int(k in local))
            model.add_hint(at,local.get(k,allowed[0]))
        require(set(local)<=entries.keys(),"lost incumbent in neighborhood")
        for (n,pid), xs in by_series.items():
            proc = procs[pid]
            ds = fixed_days[n,pid]
            model.add(sum(xs.values())<=required[n,pid]-len(ds))
            for length,cap in ((7,proc["defaultWeeklyCount"]),(proc["minIntervalDays"],1)):
                for a in range(min(xs)-length+1,max(xs)+1):
                    vals = [v for d,v in xs.items() if a<=d<a+length]
                    if vals:
                        remaining = cap-sum(a<=d<a+length for d in ds)
                        if len(vals)>remaining:
                            model.add(sum(vals)<=remaining)
        for (n,d), keys in by_patient_day.items():
            model.add_no_overlap([entries[k][2] for k in keys])
            if plans[n]["severity"]=="high":
                for ka in keys:
                    if not procs[ka[1]]["isRelaxing"]:
                        continue
                    a,ta,_=entries[ka]
                    for kb in keys:
                        if procs[kb[1]]["isRelaxing"]:
                            continue
                        b,tb,_=entries[kb]
                        model.add(ta+durations[ka[1]]<=tb).only_enforce_if([a,b])
                used=defaultdict(list)
                for target,prep in (plans[n].get("procedurePrerequisites") or {}).items():
                    if (n,target,d) in entries:
                        used[prep].append(entries[n,target,d][0])
                for prep,targets in used.items():
                    e=entries.get((n,prep,d))
                    model.add(sum(targets)<=(e[0] if e else 0))
        for (_,d), keys in by_room_day.items():
            model.add_no_overlap([entries[k][2] for k in keys])
            lengths=[hi-lo for lo,hi in work[days[d].isoweekday()]]
            model.add(sum(entries[k][0]*durations[k[1]] for k in keys)<=sum(lengths))
            for threshold in {durations[k[1]] for k in keys}:
                model.add(sum(entries[k][0] for k in keys if durations[k[1]]>=threshold)
                          <=sum(length//threshold for length in lengths))
        model.add(sum(e[0] for e in entries.values())>=len(local)+1)
        solver=cp_model.CpSolver()
        solver.parameters.max_time_in_seconds=budget
        solver.parameters.num_search_workers=1
        solver.parameters.random_seed=19+len(reports)
        solver.parameters.repair_hint=True
        solver.parameters.hint_conflict_limit=5000
        solver.parameters.stop_after_first_solution=True
        started=time.monotonic()
        status=solver.solve(model)
        report=dict(days=sorted(release),status=solver.status_name(status),
                    seconds=time.monotonic()-started,old=len(incumbent),new=len(incumbent),
                    variables=len(model.proto.variables))
        if status in (cp_model.OPTIMAL,cp_model.FEASIBLE):
            repaired=dict(frozen)
            for k,(take,at,_) in entries.items():
                if solver.boolean_value(take):
                    repaired[k]=solver.value(at)
            require(len(repaired)>len(incumbent),"target repair did not improve")
            incumbent=repaired
            report["new"]=len(incumbent)
        reports.append(report)
        print("FOCUSED_ATTEMPT "+json.dumps(report),file=sys.stderr,flush=True)

    # Very small single-date repairs first, then contiguous and separated
    # windows centered on residual room/series opportunities. The score is
    # recomputed after each gain.
    for phase,width,budget,attempts in (("single",1,1.0,12),("window",5,8,4),
                                       ("window",9,12,3),("separated",5,10,2)):
        for _ in range(attempts):
            remaining=deadline-time.monotonic()
            if remaining<1 or len(incumbent)>=demand:
                break
            scores=rank_dates()
            if phase=="single":
                scopes=[frozenset([d]) for d in scores]
            elif phase=="window":
                scopes=[frozenset(d for d in range(a,min(len(days),a+width))
                                  if work[days[d].isoweekday()])
                        for a in range(len(days)-width+1)]
            else:
                ordered=sorted(scores,key=lambda d:(-scores[d],d))
                scopes=[frozenset(ordered[i:i+width]) for i in range(min(10,len(ordered)))]
            scopes=[s for s in scopes if s and s not in tried]
            if not scopes:
                break
            release=max(scopes,key=lambda s:(sum(scores[d] for d in s),-min(s)))
            tried.add(release)
            try_scope(release,min(budget,remaining))
    rows=[]
    for (n,pid,d),t in incumbent.items():
        stamp=datetime.combine(days[d],datetime.min.time())+timedelta(minutes=t*STEP)
        rows.append(dict(patientNumber=n,procedureId=pid,startAt=stamp.strftime(STAMP),
                         endAt=(stamp+timedelta(minutes=durations[pid]*STEP)).strftime(STAMP)))
    rows.sort(key=lambda r:(r["startAt"],r["patientNumber"],r["procedureId"]))
    return dict(appointments=rows,optimizerStatus="FEASIBLE" if len(rows)>initial else "RETAINED",
                scheduledCount=len(rows),unscheduledCount=demand-len(rows),
                attempts=reports,elapsed=time.monotonic()-began)


if __name__=="__main__":
    json.dump(repair(json.load(sys.stdin),float(os.environ.get("CLINIC_CP_FOCUSED_SECONDS","85"))),sys.stdout)
    print()
