"""Bounded independent day optimization of a validated, date-fixed incumbent."""
from collections import defaultdict
from datetime import datetime, timedelta
import os
import time

from ortools.sat.python import cp_model
from cpsat_course import STAMP
from cpsat_date_time import links


def solve_day_quality(data, days, entries, domains, origins, unit, budget, began):
    plans = {p['patientNumber']: p for p in data['plans']}
    course = data.get('courseKey') or data['startDate']
    protected = defaultdict(list)
    fixed_mode = os.environ.get('CLINIC_CP_SEARCH_FIXED_DAY_QUALITY') == '1'
    for s in data.get('occupied') or []:
        if s.get('patientNumber') not in plans or s.get('sourcePlanDate', '') not in ('', course):
            continue
        if not fixed_mode:
            raise ValueError('day quality requires no protected patient sessions')
        proc = data['procedures'].get(s.get('procedureId'))
        a, b = (datetime.fromisoformat(s[k]) for k in ('startAt', 'endAt'))
        if not proc or proc.get('isOptional') or a.date()!=b.date() or b<=a or a.second or b.second or a.microsecond or b.microsecond:
            raise ValueError('unsupported protected quality interval')
        d = (a.date()-days[0]).days
        protected[s['patientNumber'],d].append((a.hour*60+a.minute,b.hour*60+b.minute))
    hints = {}
    for row in data.get('searchHint') or []:
        stamp = datetime.fromisoformat(row['startAt'])
        d = (stamp.date()-days[0]).days
        key = row['patientNumber'], row['procedureId'], d
        if key not in entries or key in hints:
            raise ValueError('day quality requires representable unique incumbent')
        minute = stamp.hour*60+stamp.minute-origins[d]
        at = minute//unit
        if minute % unit or at not in domains[key]:
            raise ValueError('day quality incumbent outside start domain')
        hints[key] = at
    expected = sum(p['procedureCounts'][pid] for p in plans.values() for pid in p['procedureIds'])
    if not hints or len(hints) != expected or set(hints) != set(entries):
        raise ValueError('day quality requires full date-fixed incumbent')
    by_day, patient_groups = defaultdict(list), defaultdict(list)
    for key in hints:
        by_day[key[2]].append(key)
        patient_groups[key[0],key[2]].append(key)
    # Keep the existing units in ordinary quality mode. Fixed quality uses
    # absolute minutes, including fixed starts that are outside the grid.
    scale = unit if fixed_mode else 1
    def gap(keys, values):
        n,_,d = keys[0]
        origin = origins[d] if fixed_mode else 0
        spans = [(origin+values[k]*scale,origin+(values[k]+entries[k][2])*scale) for k in keys]
        spans.extend(protected.get((n,d),[]))
        return max(b for a,b in spans)-min(a for a,b in spans)-sum(b-a for a,b in spans)
    old_gaps = {g:gap(keys,hints) for g,keys in patient_groups.items()}
    if min(old_gaps.values()) < 0:
        raise ValueError('invalid incumbent gap')
    day_gaps = defaultdict(int)
    for (_,d),v in old_gaps.items():
        day_gaps[d] += v
    pending = sorted((d for d in by_day if day_gaps[d]), key=lambda d:(-day_gaps[d],d))
    best = dict(hints)
    built = time.monotonic()
    deadline = began+budget
    for i,d in enumerate(pending):
        if deadline-time.monotonic() < .02:
            break
        model = cp_model.CpModel()
        present, times, resources = {}, {}, defaultdict(list)
        for key in by_day[d]:
            n,pid,_ = key
            duration = entries[key][2]
            v = model.new_bool_var(f'x_{n}_{pid}')
            model.add(v==1)
            begin = model.new_int_var_from_domain(cp_model.Domain.from_values(sorted(domains[key])),f't_{n}_{pid}')
            model.add_hint(begin,hints[key])
            present[n,pid] = v
            times[n,pid] = begin,duration,entries[key][4]
            interval = model.new_fixed_size_interval_var(begin,duration,f'i_{n}_{pid}')
            resources['p',n].append(interval)
            room = data['procedures'][pid].get('room','').strip().casefold()
            if room:
                resources['r',room].append(interval)
        for group in resources.values():
            model.add_no_overlap(group)
        objectives = []
        for n,plan in plans.items():
            keys = patient_groups.get((n,d),[])
            if not keys:
                continue
            if plan['severity']=='high':
                for a in keys:
                    for b in keys:
                        if entries[a][4] and not entries[b][4]:
                            model.add(times[a[:2]][0]+entries[a][2]<=times[b[:2]][0])
            fixed_spans = protected.get((n,d),[])
            if len(keys)+len(fixed_spans)>1:
                first = model.new_int_var(0,1440,f'first_{n}')
                last = model.new_int_var(0,1440,f'last_{n}')
                origin = origins[d] if fixed_mode else 0
                model.add_min_equality(first,[origin+times[k[:2]][0]*scale for k in keys]+[a for a,b in fixed_spans])
                model.add_max_equality(last,[origin+(times[k[:2]][0]+entries[k][2])*scale for k in keys]+[b for a,b in fixed_spans])
                duration = sum(entries[k][2]*scale for k in keys)+sum(b-a for a,b in fixed_spans)
                g = model.new_int_var(0,old_gaps[n,d],f'g_{n}')
                model.add(g==last-first-duration)
                objectives.append(g)
        links(model,present,plans,times)
        model.minimize(sum(objectives))
        left = deadline-time.monotonic()
        if left<.02:
            break
        solver = cp_model.CpSolver()
        solver.parameters.num_search_workers=1
        solver.parameters.max_time_in_seconds=min(.35,left/max(1,len(pending)-i))
        status=solver.solve(model)
        if status not in (cp_model.OPTIMAL,cp_model.FEASIBLE):
            continue
        candidate={k:solver.value(times[k[:2]][0]) for k in by_day[d]}
        gaps=[(gap(keys,candidate),old_gaps[n,d]) for (n,day),keys in patient_groups.items() if day==d]
        if all(0<=a<=b for a,b in gaps) and sum(a for a,b in gaps)<day_gaps[d]:
            best.update(candidate)
    output=[]
    for (n,pid,d),at in best.items():
        stamp=datetime.combine(days[d],datetime.min.time())+timedelta(minutes=origins[d]+at*unit)
        output.append(dict(patientNumber=n,procedureId=pid,startAt=stamp.strftime(STAMP),endAt=(stamp+timedelta(minutes=entries[n,pid,d][2]*unit)).strftime(STAMP)))
    output.sort(key=lambda r:(r['startAt'],r['patientNumber'],r['procedureId']))
    return dict(appointments=output,scheduledCount=len(output),unscheduledCount=0,optimizerStatus='FEASIBLE',modelSeconds=built-began,solveSeconds=time.monotonic()-built,searchPhase='day-quality')
