"""Segment/date master and exact daily scheduling.

The master chooses a room segment and date, not a precise start. Domains
come from the existing compact model. Only proven daily unsat cores are
returned as cuts. The caller independently validates the entire result.
"""
from collections import defaultdict
from datetime import datetime, timedelta
from fractions import Fraction
import json
import os
import sys
import time

from ortools.sat.python import cp_model
from cpsat_course import STAMP
from cpsat_date_time import links


def segment_worker_forecast(current, previous, previous_peak):
    """Conservative heuristic, not a memory bound. Samples are (v,c,bytes).
    Use the previous solve's high-water increment and next model growth.
    No history or missing cgroup counters means no forecast."""
    if current is None or previous is None or previous_peak is None:
        return None
    v,c,used = current
    old_v,old_c,old_used = previous
    growth = max(1.0, v/max(1,old_v), c/max(1,old_c))
    return used + max(0,previous_peak-old_used)*growth*1.20


def patient_fair_objectives(model, plans, counts, fixed_dates, covered, total_selected):
    """Lexicographic count, coverage, then exact-order max-min fairness.

    A fraction with denominator at most D differs from another by at least
    1/D**2. Scaling by D**2+1 preserves strict fraction ordering after floor.
    The objective coefficients bound *all* lower-priority improvements, so
    neither coverage nor fairness can buy a missing appointment.
    """
    requirements = {}
    achieved = {}
    for n, plan in plans.items():
        fixed = sum(len(fixed_dates.get((n, pid), ())) for pid in plan['procedureIds'])
        required = fixed + sum(plan['procedureCounts'][pid] for pid in plan['procedureIds'])
        if required <= 0:
            continue
        requirements[n] = required
        achieved[n] = fixed + sum(counts[n, pid] for pid in plan['procedureIds'])
    if not requirements:
        return sum(covered), (len(covered)+1)*total_selected + sum(covered)
    scale = max(requirements.values())**2 + 1
    min_ratio = model.new_int_var(0, scale, 'partial_worst_patient_ratio')
    for n, required in requirements.items():
        model.add(min_ratio * required <= achieved[n] * scale)
    # The lower tier ranges from zero through len(covered)*(scale+1)+scale.
    # A cardinality coefficient of (len(covered)+1)*(scale+1) is larger.
    coverage_objective = (scale+1)*sum(covered) + min_ratio
    partial_objective = (len(covered)+1)*(scale+1)*total_selected + coverage_objective
    return coverage_objective, partial_objective


def configure_segment_portfolio(solver, mode, samples):
    """Observe the actual portfolio, not just requested parameters.

    Only fixed-format search-strategy names and worker count are retained.
    Never forward the solver's raw search log or model details.
    """
    import re
    if mode in ('quick','release-quick','quick-lp','combined'):
        solver.parameters.subsolvers.extend(['default_lp', 'no_lp', 'quick_restart'])
    if mode in ('lp-lite','release-lp','quick-lp','combined'):
        # Disable optional LP cut generation, not model constraints or
        # the independently proven daily infeasibility cuts.
        solver.parameters.cut_level = 0
    solver.parameters.log_search_progress = True
    solver.parameters.log_to_stdout = False
    configured_cut_level = solver.parameters.cut_level
    def observe(line):
        match = re.fullmatch(r'Starting search at [0-9.]+s with ([0-9]+) workers\.', line.strip())
        if match:
            samples.append(dict(workers=int(match[1]), full=[], first=[],
                                configuredCutLevel=configured_cut_level))
            return
        match = re.fullmatch(r'[0-9]+ (full problem|first solution) subsolvers?: \[([a-zA-Z0-9_, ]*)\]', line.strip())
        if match and samples:
            samples[-1]['full' if match[1]=='full problem' else 'first'] = match[2].split(', ') if match[2] else []
    solver.log_callback = observe


def merge_segment_amos(groups):
    """Equivalent cover of positive-literal at-most-one constraints.

    Keep repeated-literal groups unchanged (their multiplicity matters).
    Discard a group only if a retained superset implies it. Merge pairs
    only into cliques of explicitly forbidden pairs, never just connected
    components. Every original forbidden pair remains covered.
    """
    repeated, unique = [], set()
    for group in groups:
        signature = tuple(sorted(group))
        if len(set(signature)) != len(signature):
            repeated.append(signature)
        elif len(signature) > 1:
            unique.add(signature)
    kept, memberships = [], defaultdict(list)
    def retain(group):
        ids = frozenset(group)
        if any(ids <= other for other in memberships[group[0]]):
            return
        kept.append(group)
        for i in group:
            memberships[i].append(ids)
    for group in sorted((g for g in unique if len(g) > 2), key=lambda g: (-len(g), g)):
        retain(group)
    edges = {g for g in unique if len(g) == 2 and
             not any(g[1] in other for other in memberships[g[0]])}
    neighbours = defaultdict(set)
    for a,b in edges:
        neighbours[a].add(b)
        neighbours[b].add(a)
    for a,b in sorted(edges):
        if (a,b) not in edges:
            continue
        clique = [a,b]
        candidates = neighbours[a] & neighbours[b]
        while candidates:
            c = min(candidates)
            clique.append(c)
            candidates &= neighbours[c]
        for i,u in enumerate(clique):
            for v in clique[i+1:]:
                edges.discard(tuple(sorted((u,v))))
        retain(tuple(sorted(clique)))
    return kept + repeated


def frequency_windows(dates, fixed, weekly, spacing):
    """Original window inequalities, in original order, with date sets."""
    windows = []
    if fixed:
        for start in sorted(set(dates) | set(fixed)):
            group = tuple(d for d in dates if start <= d < start+7)
            if group:
                windows.append(('fixedWeekly', group,
                                max(0, weekly-sum(start <= f < start+7 for f in fixed))))
    for d in dates:
        for kind, width, limit in (('weekly', 7, weekly), ('spacing', spacing, 1)):
            group = tuple(t for t in dates if d <= t < d+width)
            if len(group) > limit:
                windows.append((kind, group, limit))
    return windows


def compact_frequency_windows(windows, demand, spacing, stats):
    """Preserve the feasible Boolean assignments under the exact demand.

    Every discarded inequality is tautological under Boolean bounds,
    exact demand, or is implied by a retained superset with a no-larger
    RHS. Weekly inequalities can additionally follow from spacing:
    greedy earliest-date packing gives the exact maximum cardinality of
    a set of dates separated by at least spacing. The spacing constraints
    themselves are never removed using this packing argument.
    """
    candidates = []
    for i, (kind, group, limit) in enumerate(windows):
        counts = stats[kind]
        counts['original'] += 1
        if limit >= min(len(group), demand):
            counts['trivial'] += 1
            continue
        if kind != 'spacing':
            count, last = 0, None
            for d in sorted(group):
                if last is None or d-last >= spacing:
                    count += 1
                    last = d
            if count <= limit:
                counts['spacingImplied'] += 1
                continue
        candidates.append((i, kind, frozenset(group), limit))
    kept = []
    # Dominators first: smaller bound, then larger group. Equal copies
    # retain the earliest original occurrence.
    for i, kind, group, limit in sorted(candidates, key=lambda x:(x[3],-len(x[2]),x[0])):
        if any(group <= other and bound <= limit for _, _, other, bound in kept):
            stats[kind]['dominated'] += 1
        else:
            kept.append((i, kind, group, limit))
            stats[kind]['retained'] += 1
    return [windows[i] for i, _, _, _ in sorted(kept)]


def connected_cells(cells):
    result = []
    for tick in sorted(cells):
        if result and result[-1][1] == tick:
            result[-1] = (result[-1][0], tick + 1)
        else:
            result.append((tick, tick + 1))
    return result


def tiling_starts(lo, hi, choices):
    """Starts on at least one relaxed complete tiling of [lo, hi).

    Ignore identity/series constraints here, so pruning is necessary only.
    choices contains (option, duration, allowed starts).
    """
    edges = defaultdict(set)
    for _, duration, allowed in choices:
        for at in allowed:
            edges[at].add(at + duration)
    forward = {lo}
    for at in range(lo, hi):
        if at in forward:
            forward.update(edges[at])
    backward = {hi}
    for at in range(hi-1, lo-1, -1):
        if edges[at] & backward:
            backward.add(at)
    return {opt: [at for at in allowed if at in forward and at+duration in backward]
            for opt, duration, allowed in choices}


def recover_daily_subset(daily, present, times, selectors, chosen, seconds):
    """Return an exact feasible subset of one master assignment, or none.

    Only remove appointments; every retained option keeps its date and
    segment. The original daily medical constraints, including distinct
    prerequisite witnesses, remain active. Never cut on UNKNOWN.
    """
    repair = daily.clone()
    repair.clear_assumptions()
    allowed = set(chosen)
    for opt, lit in selectors.items():
        if opt not in allowed:
            repair.add(lit == 0)
    repair.maximize(sum(present.values()))
    solver = cp_model.CpSolver()
    solver.parameters.num_search_workers = 1
    solver.parameters.max_time_in_seconds = seconds
    status = solver.solve(repair)
    if status not in (cp_model.OPTIMAL, cp_model.FEASIBLE):
        return []
    return [(n, pid, solver.value(times[n,pid][0]), times[n,pid][1])
            for (n,pid), v in present.items() if solver.boolean_value(v)]


def validate_fixed_links(plans, procedures, slots):
    """Check visible protected targets using distinct protected preparations.
    Fully protected series may be absent from residual plans; the caller
    must separately audit the original full plan."""
    groups = defaultdict(list)
    for slot in slots:
        n, pid = slot['patientNumber'], slot['procedureId']
        start, end = (datetime.fromisoformat(slot[k]) for k in ('startAt', 'endAt'))
        if end <= start or start.date() != end.date():
            raise ValueError('invalid linked fixed interval')
        if not procedures[pid].get('isOptional'):
            groups[n, start.date()].append((pid, start, end))
    for (n, _), rows in groups.items():
        plan = plans[n]
        if plan['severity'] != 'high':
            continue
        choices = {k: [v] for k, v in (plan.get('procedurePrerequisites') or {}).items()}
        choices.update({k: v for k, v in (plan.get('procedurePrerequisiteAlternatives') or {}).items() if v})
        targets = [i for i, (pid, _, _) in enumerate(rows) if choices.get(pid)]
        edges = {i: [j for j, (pid, _, end) in enumerate(rows)
                     if i != j and pid in choices[rows[i][0]] and end <= rows[i][1]]
                 for i in targets}
        owner = {}
        def augment(i, seen):
            for j in edges[i]:
                if j in seen:
                    continue
                seen.add(j)
                if j not in owner or augment(owner[j], seen):
                    owner[j] = i
                    return True
            return False
        for i in targets:
            if not augment(i, set()):
                raise ValueError('linked fixed target requires distinct earlier protected preparation')


def partial_series_capacity(dates, required, spacing, weekly):
    """Earliest-first maximum in a single series, ignoring fixed weekly
    usage and resource competition. Moving an occurrence earlier cannot
    restrict a later occurrence in either rolling-window constraint.
    """
    chosen = []
    for d in sorted(dates):
        if len(chosen) == required:
            break
        if chosen and d-chosen[-1] < spacing:
            continue
        if len(chosen) >= weekly and d-chosen[-weekly] < 7:
            continue
        chosen.append(d)
    return len(chosen)


def partial_count_upper(plans, procs, capacities, room_caps, seconds):
    """Small count-only relaxation. All daily distinct matching constraints
    imply the aggregate matching below; room caps are independently proven
    relaxations. Use only a proven optimum, never a feasible objective.
    """
    model = cp_model.CpModel()
    counts = {k: model.new_int_var(0, cap, f'c_{k[0]}_{k[1]}')
              for k, cap in capacities.items()}
    rooms = defaultdict(list)
    for (n, pid), v in counts.items():
        rooms[procs[pid].get('room', '').strip().casefold()].append(v)
    for room, cap in room_caps.items():
        model.add(sum(rooms[room]) <= cap)
    for n, plan in plans.items():
        if plan['severity'] != 'high':
            continue
        choices = {k: [v] for k, v in (plan.get('procedurePrerequisites') or {}).items()}
        choices.update({k: v for k, v in (plan.get('procedurePrerequisiteAlternatives') or {}).items() if v})
        used = defaultdict(list)
        for target, preps in choices.items():
            if (n, target) not in counts:
                continue
            witnesses = []
            for prep in preps:
                if (n, prep) in counts:
                    w = model.new_int_var(0, min(capacities[n, target], capacities[n, prep]),
                                          f'w_{n}_{target}_{prep}')
                    witnesses.append(w)
                    used[prep].append(w)
            model.add(sum(witnesses) == counts[n, target])
        for prep, witnesses in used.items():
            model.add(sum(witnesses) <= counts[n, prep])
    total = sum(counts.values())
    model.maximize(total)
    solver = cp_model.CpSolver()
    solver.parameters.num_search_workers = 1
    solver.parameters.max_time_in_seconds = max(.001, seconds)
    status = solver.solve(model)
    if status == cp_model.OPTIMAL:
        return int(solver.value(total)), True
    # The sum of per-series capacities is still a safe upper bound, but it
    # is not necessarily attainable. Do not spend the target-feasibility
    # phase trying to hit an unproven relaxation value.
    return sum(capacities.values()), False


def solve_segment_date_time(data, days, entries, domains, origins, unit, budget, workers, began):
    deadline = began + budget
    try:
        segment_seed = int(os.environ.get('CLINIC_CP_SEARCH_SEGMENT_SEED', '1'))
    except ValueError as exc:
        raise ValueError('invalid segment random seed') from exc
    if not 1 <= segment_seed <= 2147483647:
        raise ValueError('segment random seed must be in [1, 2147483647]')
    max_partial = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL') == '1'
    target_first = max_partial and os.environ.get('CLINIC_CP_SEARCH_SEGMENT_PARTIAL_TARGET') == '1'
    count_target = max_partial and os.environ.get('CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET') == '1'
    count_probe = count_target and os.environ.get('CLINIC_CP_SEARCH_SEGMENT_COUNT_PROBE') == '1'
    fair_tiebreak = count_probe and os.environ.get('CLINIC_CP_SEARCH_SEGMENT_FAIR_TIEBREAK') == '1'
    if target_first and count_target:
        raise ValueError('choose either coverage-first target or count-only target')
    target_stage = None
    memory_mode = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_MEMORY')
    compact_memory = (memory_mode in ('1', '2')
                      and os.environ.get('CLINIC_CP_SEARCH_HYBRID_EXACT') not in ('1', '2'))
    trim_heap = None
    if compact_memory and memory_mode == '2':
        # Experimental Linux allocator maintenance only. Never discard a
        # solver result, change domains, or interrupt a live native solve.
        import ctypes
        try:
            trim_heap = ctypes.CDLL(None).malloc_trim
            trim_heap.argtypes = [ctypes.c_size_t]
            trim_heap.restype = ctypes.c_int
        except (AttributeError, OSError):
            raise RuntimeError('segment memory mode 2 requires malloc_trim')
    profile_memory = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_PROFILE') == '1'
    merge_amos = (compact_memory and os.environ.get('CLINIC_CP_SEARCH_SEGMENT_MERGE_AMO') == '1')
    compact_links = (compact_memory and not merge_amos and
                     os.environ.get('CLINIC_CP_SEARCH_SEGMENT_COMPACT_LINKS') == '1')
    compact_frequency = (compact_memory and not merge_amos and not compact_links and
                         os.environ.get('CLINIC_CP_SEARCH_SEGMENT_COMPACT_FREQUENCY') == '1')
    if max_partial and (merge_amos or compact_links or compact_frequency or
                        os.environ.get('CLINIC_CP_SEARCH_HYBRID_EXACT') in ('1', '2')):
        raise ValueError('partial maximum requires the unmodified segmented constraints')
    frequency_stats = None
    if compact_frequency:
        frequency_stats = {kind:dict(original=0, retained=0, trivial=0, dominated=0, spacingImplied=0)
                           for kind in ('fixedWeekly','weekly','spacing')}
    plans = {p['patientNumber']: p for p in data['plans']}
    procs = data['procedures']
    course = data.get('courseKey') or data['startDate']
    fixed_dates = defaultdict(list)
    fixed_slots = []
    linked_fixed = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_LINKED_FIXED') == '1'
    for s in data.get('occupied') or []:
        n = s.get('patientNumber')
        if n not in plans or s.get('sourcePlanDate', '') not in ('', course):
            continue
        if os.environ.get('CLINIC_CP_SEARCH_SEGMENT_FIXED') != '1':
            raise ValueError('segment-date trial requires no fixed patient sessions')
        pid = s.get('procedureId')
        if pid not in procs:
            raise ValueError('unknown fixed patient procedure')
        plan = plans[n]
        choices = {k: [v] for k, v in (plan.get('procedurePrerequisites') or {}).items()}
        choices.update({k: v for k, v in (plan.get('procedurePrerequisiteAlternatives') or {}).items() if v})
        if not linked_fixed and plan['severity'] == 'high' and (pid in choices or any(pid in v for v in choices.values())):
            raise ValueError('linked fixed patient procedure requires prerequisite matching')
        if linked_fixed:
            fixed_slots.append(s)
        fixed_dates[n, pid].append((datetime.fromisoformat(s['startAt']).date()-days[0]).days)
    if linked_fixed:
        validate_fixed_links(plans, procs, fixed_slots)
    master = cp_model.CpModel()
    room_cells = defaultdict(set)
    patient_cells = defaultdict(set)
    by_day = defaultdict(list)
    room_of = {}
    for key, e in entries.items():
        n, pid, d = key
        room = procs[pid].get('room', '').strip().casefold()
        room_of[key] = room
        cells = {t for at in domains[key] for t in range(at, at + e[2])}
        if room:
            room_cells[room, d].update(cells)
        patient_cells[n, d].update(cells)
        by_day[d].append(key)
    room_segments = {key: connected_cells(cells) for key, cells in room_cells.items()}
    patient_segments = {key: connected_cells(cells) for key, cells in patient_cells.items()}
    if compact_memory:
        room_cells.clear()
        patient_cells.clear()
    take, options = {}, {}
    by_key, series, room_load, patient_load = (defaultdict(list) for _ in range(4))
    by_patient_day = defaultdict(list)
    for key, e in entries.items():
        n, pid, d = key
        duration = e[2]
        room = room_of[key]
        v = master.new_bool_var(f'd_{n}_{pid}_{d}')
        take[key] = v
        series[n, pid].append((d, v))
        # Split by BOTH patient and room connected components. Every legal
        # interval is wholly inside one component of each resource.
        pseg = patient_segments[n, d]
        rseg = room_segments[room, d] if room else pseg
        grouped = defaultdict(list)
        for at in sorted(domains[key]):
            r = next(i for i, (a, z) in enumerate(rseg) if a <= at and at + duration <= z)
            p = next(i for i, (a, z) in enumerate(pseg) if a <= at and at + duration <= z)
            grouped[r, p].append(at)
        for (r, p), allowed in grouped.items():
            opt = (*key, r, p)
            b = v if compact_memory and len(grouped) == 1 else master.new_bool_var(f's_{n}_{pid}_{d}_{r}_{p}')
            options[opt] = (b, allowed)
            by_key[key].append(opt)
            by_patient_day[n, d].append(opt)
            patient_load[n, d, p].append((b, duration))
            if room:
                room_load[room, d, r].append((b, duration))
        if not compact_memory or len(grouped) != 1:
            master.add(sum(options[o][0] for o in by_key[key]) == v)
    counts, capacities = {}, {}
    for n, plan in plans.items():
        for pid in plan['procedureIds']:
            dates = series[n, pid]
            proc = procs[pid]
            required = plan['procedureCounts'][pid]
            if max_partial:
                cap = partial_series_capacity([d for d, _ in dates], required,
                                              max(1, proc['minIntervalDays']),
                                              proc.get('defaultWeeklyCount') or 7)
                capacities[n, pid] = cap
                count = master.new_int_var(0, cap, f'count_{n}_{pid}')
                counts[n, pid] = count
                master.add(sum(v for _, v in dates) == count)
            else:
                master.add(sum(v for _, v in dates) == required)
            fixed = fixed_dates.get((n, pid), [])
            if compact_frequency:
                by_date = dict(dates)
                spacing = max(1, proc['minIntervalDays'])
                windows = frequency_windows(list(by_date), fixed,
                                            proc.get('defaultWeeklyCount') or 7, spacing)
                for kind, group, limit in compact_frequency_windows(
                        windows, plan['procedureCounts'][pid], spacing, frequency_stats):
                    master.add(sum(by_date[d] for d in group) <= limit)
                continue
            if fixed:
                # Common compact domains already enforce fixed-day spacing
                # and fixed-session occupancy, including relaxing-first.
                # Weekly capacity must also include immutable sessions in
                # every rolling window, including those beginning before
                # the first newly selected date.
                weekly = proc.get('defaultWeeklyCount') or 7
                for start_day in sorted({d for d, _ in dates} | set(fixed)):
                    group = [v for t, v in dates if start_day <= t < start_day+7]
                    remaining = weekly-sum(start_day <= f < start_day+7 for f in fixed)
                    if group:
                        master.add(sum(group) <= max(0, remaining))
            for d, _ in dates:
                for width, limit in ((7, proc.get('defaultWeeklyCount') or 7),
                                     (max(1, proc['minIntervalDays']), 1)):
                    group = [v for t, v in dates if d <= t < d + width]
                    if len(group) > limit:
                        master.add(sum(group) <= limit)
    for loads, segments in ((room_load, room_segments), (patient_load, patient_segments)):
        for (resource, d, segment), group in loads.items():
            lo, hi = segments[resource, d][segment]
            if not compact_memory or sum(duration for _, duration in group) > hi-lo:
                master.add(sum(v * duration for v, duration in group) <= hi - lo)
            for threshold in sorted({duration for _, duration in group}):
                eligible = [v for v, duration in group if duration >= threshold]
                if not compact_memory or len(eligible) > (hi-lo)//threshold:
                    master.add(sum(eligible) <= (hi-lo)//threshold)
    # Every room must accommodate its entire prescribed duration. Tighten
    # the per-segment load bounds using bounded subset sums, ignoring the
    # other resource and patient constraints (a relaxation). If the sum of
    # local packing upper bounds equals demand, each segment must attain
    # its upper bound. This uses no witness or procedure-name assumptions.
    required_volume = defaultdict(int)
    for plan in plans.values():
        for pid in plan['procedureIds']:
            proc = procs[pid]
            room = proc.get('room', '').strip().casefold()
            if room:
                required_volume[room] += plan['procedureCounts'][pid] * (proc['durationMinutes'] + proc.get('preparationMinutes', 0)) // unit
    partial_upper = None
    selected_volume = {}
    if max_partial:
        room_counts, room_demand, room_volumes = defaultdict(list), defaultdict(int), defaultdict(list)
        for (n, pid), count in counts.items():
            proc = procs[pid]
            room = proc.get('room', '').strip().casefold()
            room_counts[room].append(count)
            room_demand[room] += plans[n]['procedureCounts'][pid]
            if room:
                duration = (proc['durationMinutes'] + proc.get('preparationMinutes', 0)) // unit
                room_volumes[room].append(count * duration)
        room_caps = json.loads(os.environ.get('CLINIC_CP_SEARCH_CACHED_ROOM_CAPS') or '{}')
        for room, cap in room_caps.items():
            if not room or room not in room_demand or type(cap) is not int or not 0 <= cap <= room_demand[room]:
                raise ValueError('invalid cached room cap for partial maximum')
            master.add(sum(room_counts[room]) <= cap)
        for room, terms in room_volumes.items():
            volume = master.new_int_var(0, required_volume[room], f'volume_{room}')
            master.add(volume == sum(terms))
            selected_volume[room] = volume
        partial_upper, partial_upper_proven = partial_count_upper(
            plans, procs, capacities, room_caps,
            min(.25, max(.001, (deadline-time.monotonic())*.05)))
        total_selected = sum(counts.values())
        master.add(total_selected <= partial_upper)
        # A soft secondary objective: never sacrifice even one appointment
        # to reach another patient. Fixed mandatory sessions already count
        # as treatment; full fairness ratios are assessed separately.
        covered = []
        for n, plan in plans.items():
            if any(patient == n and procs[pid].get('isOptional') is not True
                   for patient, pid in fixed_dates):
                continue
            cap = sum(capacities[n, pid] for pid in plan['procedureIds'])
            if not cap:
                continue
            v = master.new_bool_var(f'covered_{n}')
            count = sum(counts[n, pid] for pid in plan['procedureIds'])
            master.add(count >= v)
            master.add(count <= cap*v)
            covered.append(v)
        # Never make cardinality search harder for an unverified fairness
        # objective. The optional secondary model is built only after a fully
        # validated solution has attained the input-derived count upper bound.
        target_objective = sum(covered)
        partial_objective = (len(covered)+1)*total_selected + target_objective
        if target_first:
            # The target is computed exclusively from the input relaxation.
            # Keep it reversible: neither failed coverage nor timeout proves
            # that the cardinality target is impossible.
            target_gate = master.new_bool_var('partial_target')
            master.add(total_selected == partial_upper).only_enforce_if(target_gate)
            target_stage = 'covered' if covered else 'count'
            master.add_assumptions([target_gate] + covered)
        elif count_target and partial_upper_proven:
            # Count-first: try the independently solved relaxation upper
            # without imposing patient coverage. With count fixed, maximize
            # coverage; if the target fails, restore the lexicographic count
            # then coverage objective below.
            target_gate = master.new_bool_var('partial_count_target')
            master.add(total_selected == partial_upper).only_enforce_if(target_gate)
            target_stage = 'count'
            master.add_assumption(target_gate)
            master.maximize(target_objective)
        else:
            master.maximize(partial_objective)
    packing_bounds, room_upper = {}, defaultdict(int)
    for (room, d, seg), group in room_load.items():
        lo, hi = room_segments[room, d][seg]
        length = hi-lo
        possible = 1
        mask = (1 << (length+1))-1
        for _, duration in group:
            possible |= (possible << duration) & mask
        maximum = possible.bit_length()-1
        packing_bounds[room,d,seg] = (possible, maximum)
        room_upper[room] += maximum
    exact_segments = 0
    saturated_segments = set()
    for (room,d,seg), group in room_load.items():
        possible, maximum = packing_bounds[room,d,seg]
        minimum = max(0, required_volume[room] - (room_upper[room]-maximum))
        load = sum(v*duration for v,duration in group)
        if max_partial:
            # The room's actual selected volume replaces prescribed volume.
            # The other segments can hold at most their packing maxima.
            master.add(load >= selected_volume[room] - (room_upper[room]-maximum))
            master.add_linear_expression_in_domain(load, cp_model.Domain.from_values(
                [i for i in range(maximum+1) if (possible >> i) & 1]))
        elif minimum > maximum:
            master.add_bool_or([])
        elif minimum == maximum:
            master.add(load == maximum)
            exact_segments += 1
            lo, hi = room_segments[room,d][seg]
            if maximum == hi-lo:
                saturated_segments.add((room,d,seg))
        else:
            master.add_linear_expression_in_domain(load, cp_model.Domain.from_values(
                [i for i in range(minimum, maximum+1) if (possible >> i) & 1]))
    # Hybrid: exact-cover literals share the master's segment selectors.
    # Only saturated segments are encoded, with a bounded number of new
    # literals. No independent second solver or additional time budget.
    hybrid = os.environ.get('CLINIC_CP_SEARCH_HYBRID_EXACT') == '1'
    lazy_hybrid = os.environ.get('CLINIC_CP_SEARCH_HYBRID_EXACT') == '2'
    cover_starts = {}
    cover_segments = cover_variables = cover_terms = 0
    lazy_groups = defaultdict(list)
    disabled_options = set()
    if lazy_hybrid:
        groups = defaultdict(list)
        for opt, (_, allowed) in options.items():
            key = opt[:3]
            r = room_of[key], key[2], opt[3]
            if r in saturated_segments:
                groups[r].append((opt, entries[key][2], allowed))
        for (room, d, seg), candidates in groups.items():
            lo, hi = room_segments[room,d][seg]
            legal = tiling_starts(lo, hi, candidates)
            for opt, _, _ in candidates:
                b = options[opt][0]
                if not legal[opt]:
                    master.add(b == 0)
                    disabled_options.add(opt)
                else:
                    options[opt] = b, legal[opt]
            lazy_groups[d].append((lo, hi, [(o, duration) for o, duration, _ in candidates if o not in disabled_options]))
    if hybrid:
        groups = defaultdict(list)
        for opt, (_, allowed) in options.items():
            key = opt[:3]
            r = room_of[key], key[2], opt[3]
            if r in saturated_segments:
                groups[r].append((opt, entries[key][2], allowed))
        # Small, highly constrained tilings give useful propagation with
        # modest memory. Never select by case id, procedure name or witness.
        ordered = sorted(groups, key=lambda r: (sum(len(a) for _, _, a in groups[r]), r))
        for r in ordered:
            room, d, seg = r
            lo, hi = room_segments[room,d][seg]
            candidates = groups[r]
            legal = tiling_starts(lo, hi, candidates)
            extra = sum(len(a) for a in legal.values() if len(a)>1)
            terms = sum(len(legal[o])*duration for o,duration,_ in candidates)
            if cover_variables+extra > 10000 or cover_terms+terms > 60000:
                continue
            cells = defaultdict(list)
            for opt, duration, _ in candidates:
                b = options[opt][0]
                starts = legal[opt]
                if not starts:
                    master.add(b == 0)
                    continue
                options[opt] = b, starts
                literals = {at: (b if len(starts)==1 else master.new_bool_var(f'h_{b.index}_{at}')) for at in starts}
                if len(starts)>1:
                    master.add(sum(literals.values()) == b)
                cover_starts[opt] = literals
                for at, lit in literals.items():
                    for tick in range(at, at+duration):
                        cells[tick].append(lit)
            for tick in range(lo, hi):
                master.add_exactly_one(cells[tick])
            cover_segments += 1
            cover_variables += extra
            cover_terms += terms
        # Couple the chosen precise starts of covered rooms through patient
        # time; uncovered options contribute only their compulsory cells.
        patient_cover = defaultdict(list)
        for opt, (b, allowed) in options.items():
            n, pid, d = opt[:3]
            duration = entries[opt[:3]][2]
            if opt in cover_starts:
                for at, lit in cover_starts[opt].items():
                    for tick in range(at, at+duration):
                        patient_cover[n,d,tick].append(lit)
            else:
                for tick in range(allowed[-1], allowed[0]+duration):
                    patient_cover[n,d,tick].append(b)
        for group in patient_cover.values():
            if len(group)>1:
                master.add_at_most_one(group)
    amo_groups, amo_vars = [], {}
    pair_count = compulsory_count = 0
    def add_master_amo(group):
        if not merge_amos:
            master.add_at_most_one(group)
            return
        amo_groups.append(tuple(v.index for v in group))
        amo_vars.update((v.index, v) for v in group)

    # Necessary pairwise time compatibility on each patient-day. A pair
    # may be selected only if at least one permitted order is possible.
    for (n, d), opts in by_patient_day.items():
        high = plans[n]['severity'] == 'high'
        for i, a in enumerate(opts):
            av, ad = options[a]
            ae = entries[a[:3]]
            for b in opts[i+1:]:
                if a[1] == b[1]:
                    continue
                bv, bd = options[b]
                be = entries[b[:3]]
                ab = ad[0] + ae[2] <= bd[-1] and not (high and be[4] and not ae[4])
                ba = bd[0] + be[2] <= ad[-1] and not (high and ae[4] and not be[4])
                if not ab and not ba:
                    add_master_amo((av, bv))
                    pair_count += 1
    # A selected option occupies every cell common to all its legal starts.
    # Such compulsory parts must be disjoint for each patient and room.
    if os.environ.get('CLINIC_CP_SEARCH_SEGMENT_COMPULSORY') == '1':
        compulsory = defaultdict(list)
        for opt, (v, allowed) in options.items():
            key = opt[:3]
            n, pid, d = key
            for tick in range(allowed[-1], allowed[0] + entries[key][2]):
                compulsory['p', n, d, tick].append(v)
                if room_of[key]:
                    compulsory['r', room_of[key], d, tick].append(v)
        seen = set()
        for group in compulsory.values():
            if len(group) > 1:
                if compact_memory:
                    signature = tuple(sorted(v.index for v in group))
                    if signature in seen:
                        continue
                    seen.add(signature)
                add_master_amo(group)
                compulsory_count += 1
        if compact_memory:
            compulsory.clear()
            seen.clear()
    merge_stats = None
    if merge_amos:
        merged = merge_segment_amos(amo_groups)
        merge_stats = dict(pairwise=pair_count, compulsory=compulsory_count,
                           merged=len(merged), originalTerms=sum(map(len, amo_groups)),
                           mergedTerms=sum(map(len, merged)))
        for group in merged:
            master.add_at_most_one([amo_vars[i] for i in group])
        amo_groups.clear()
        amo_vars.clear()
        del merged
    link_stats = None
    if compact_links:
        link_stats = {phase: dict(witnesses=0, equalities=0, singleCapacity=0)
                      for phase in ('initial', 'activated')}
    for d, keys in by_day.items():
        links(master, {(n, pid): take[n, pid, d] for n, pid, _ in keys}, plans,
              compact_single=compact_links, stats=link_stats['initial'] if compact_links else None)
    room_segment_count = len(room_load)
    if compact_memory:
        # These indices are needed only during master construction.
        series.clear()
        room_load.clear()
        patient_load.clear()
        by_patient_day.clear()
        packing_bounds.clear()
        room_segments.clear()
        patient_segments.clear()
    # Only the ordinary validated search incumbent is advisory; never use
    # the planted reference. Do not hint zero dates.
    start = days[0]
    for row in data.get('searchHint') or []:
        stamp = datetime.fromisoformat(row['startAt'])
        d = (stamp.date() - start).days
        key = (row['patientNumber'], row['procedureId'], d)
        if key not in by_key:
            continue
        minute = stamp.hour * 60 + stamp.minute - origins[d]
        if minute % unit:
            continue
        for opt in by_key[key]:
            if minute // unit in options[opt][1]:
                master.add_hint(options[opt][0], 1)
                break

    def build_day(d, keys, activate=False):
        nonlocal cover_segments, cover_variables, cover_terms
        daily = master if activate else cp_model.CpModel()
        present, times, resources, selectors, mapping = {}, {}, defaultdict(list), {}, {}
        for key in keys:
            n, pid, _ = key
            pair = n, pid
            duration = entries[key][2]
            v = take[key] if activate else daily.new_bool_var(f'x_{n}_{pid}')
            begin = daily.new_int_var_from_domain(cp_model.Domain.from_values(sorted(domains[key])), f't_{n}_{pid}_{d}')
            present[pair] = v
            times[pair] = (begin, duration, entries[key][4])
            mapping[v.index] = take[key]
            interval = daily.new_optional_fixed_size_interval_var(begin, duration, v, f'i_{n}_{pid}')
            resources['p', n].append(interval)
            if room_of[key]:
                resources['r', room_of[key]].append(interval)
            choices = []
            for opt in by_key[key]:
                b = options[opt][0] if activate else (
                    v if compact_memory and len(by_key[key]) == 1 else
                    daily.new_bool_var(f's_{n}_{pid}_{opt[3]}_{opt[4]}'))
                selectors[opt] = b
                mapping[b.index] = options[opt][0]
                choices.append(b)
                if opt in disabled_options:
                    daily.add(b == 0)
                if not compact_memory or options[opt][1] != sorted(domains[key]):
                    daily.add_linear_expression_in_domain(begin, cp_model.Domain.from_values(options[opt][1])).only_enforce_if(b)
                if activate and opt in cover_starts:
                    for at, lit in cover_starts[opt].items():
                        daily.add(begin == at).only_enforce_if(lit)
            # Activated days already use the master's selection equation.
            if not compact_memory or (not activate and len(choices) != 1):
                daily.add(sum(choices) == v)
        for group in resources.values():
            daily.add_no_overlap(group)
        for n, plan in plans.items():
            if plan['severity'] != 'high':
                continue
            relax = [k for k in times if k[0] == n and times[k][2]]
            normal = [k for k in times if k[0] == n and not times[k][2]]
            for a in relax:
                for b in normal:
                    daily.add(times[a][0] + times[a][1] <= times[b][0]).only_enforce_if([present[a], present[b]])
        links(daily, present, plans, times, compact_single=compact_links,
              stats=link_stats['activated'] if compact_links and activate else None)
        if activate and lazy_hybrid:
            # Add exact cover only on promoted days; use the same master
            # selectors and precise start variables as the interval model.
            for lo, hi, candidates in sorted(lazy_groups[d], key=lambda g: sum(len(options[o][1]) for o, _ in g[2])):
                extra = sum(len(options[o][1]) for o, _ in candidates if len(options[o][1]) > 1)
                terms = sum(len(options[o][1])*duration for o, duration in candidates)
                if extra > 160 or cover_variables+extra > 2200 or cover_terms+terms > 14000:
                    continue
                cells = defaultdict(list)
                for opt, duration in candidates:
                    b, starts = options[opt]
                    begin = times[opt[:2]][0]
                    literals = [b if len(starts)==1 else daily.new_bool_var(f'lh_{b.index}_{at}') for at in starts]
                    if len(starts)>1:
                        daily.add(sum(literals)==b)
                    for at, lit in zip(starts, literals):
                        daily.add(begin == at).only_enforce_if(lit)
                        for tick in range(at, at+duration):
                            cells[tick].append(lit)
                for tick in range(lo, hi):
                    daily.add_exactly_one(cells[tick])
                cover_segments += 1
                cover_variables += extra
                cover_terms += terms
        return daily, present, times, selectors, mapping
    reuse_mode = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_REUSE')
    reuse = reuse_mode == '1'
    compact_storage = reuse_mode in ('1', '2')
    retain_partial = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_PARTIAL') == '1'
    search_deadline = deadline - min(1.2, budget*0.10) if retain_partial else deadline
    daily_models = {} if compact_storage else {d: build_day(d, keys) for d, keys in by_day.items()}
    day_options = {d: [o for key in keys for o in by_key[key]] for d, keys in by_day.items()}
    activate_conflicts = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_ACTIVATE') == '1'
    activated = {}
    built = time.monotonic()
    # An opt-in, global wall-clock cap for the equality-to-upper experiment.
    # The normal lexicographic count optimizer keeps the rest of the budget.
    # Unlike a per-round fraction, this also bounds repeated daily conflicts.
    probe_deadline = (built + max(.05, (search_deadline-built)*.20)
                      if count_probe and target_stage == 'count' else None)
    trace = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_TRACE') == '1'
    def trace_metric(event, **fields):
        # The Go caller parses ONLY these aggregate, numeric search events.
        # Never include clinical identifiers, timestamps or procedure data.
        if trace:
            print('SEGMENT_TRACE '+json.dumps(dict(event=event, **fields),
                  separators=(',', ':')), file=sys.stderr, flush=True)
    if trace:
        print(f'SEGMENT_MODEL build={built-began:.3f} dates={len(take)} options={len(options)} days={len(by_day)} exact_segments={exact_segments} room_segments={room_segment_count} cover_segments={cover_segments} cover_variables={cover_variables}', file=sys.stderr, flush=True)
        trace_metric('model', days=len(by_day), options=len(options), elapsedSeconds=round(built-began, 3))
    solver = cp_model.CpSolver()
    solver.parameters.num_search_workers = workers
    solver.parameters.random_seed = segment_seed
    cache = {}
    cache_hits = 0
    rounds = cuts = 0
    expected = sum(p['procedureCounts'][pid] for p in plans.values() for pid in p['procedureIds'])
    best_partial, best_failed = [], []
    checkpoint = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_CHECKPOINT') == '1'
    adaptive_workers = (workers == 4 and trim_heap is not None
                        and os.environ.get('CLINIC_CP_SEARCH_SEGMENT_ADAPTIVE_WORKERS') == '1')
    release_round = (workers == 4 and trim_heap is not None and compact_storage
                     and not adaptive_workers
                     and os.environ.get('CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND') == '1')
    portfolio_mode = os.environ.get('CLINIC_CP_SEARCH_SEGMENT_PORTFOLIO')
    portfolio = None
    if (portfolio_mode in ('control','release','quick','lp-lite','release-quick','release-lp','quick-lp','combined') and workers == 4 and compact_memory
            and release_round == (portfolio_mode in ('release','release-quick','release-lp','combined'))
            and not (adaptive_workers or merge_amos or compact_links or compact_frequency)):
        portfolio = []
        configure_segment_portfolio(solver, portfolio_mode, portfolio)
    last_before, last_peak = None, None
    chosen_workers = workers
    def memory_sample(stage):
        if not profile_memory and not adaptive_workers:
            return None
        try:
            with open('/sys/fs/cgroup/memory.current', encoding='ascii') as f:
                current = int(f.read())
            with open('/sys/fs/cgroup/memory.peak', encoding='ascii') as f:
                peak = int(f.read())
        except (OSError, ValueError):
            return None
        v,c = len(master.proto.variables),len(master.proto.constraints)
        if profile_memory:
            print(f'SEGMENT_MEMORY {stage} {rounds} {v} {c} {current} {peak}',
                  file=sys.stderr, flush=True)
        return (v,c,current),peak
    fairness_stage = False
    fairness_deadline = None
    def fairness_key(rows):
        placed = defaultdict(int)
        for r in rows:
            placed[r['patientNumber']] += 1
        fractions = []
        covered_patients = 0
        for n, plan in plans.items():
            fixed = sum(len(fixed_dates.get((n, pid), ())) for pid in plan['procedureIds'])
            required = fixed + sum(plan['procedureCounts'][pid] for pid in plan['procedureIds'])
            if required:
                achieved = placed[n] + fixed
                fractions.append(Fraction(achieved, required))
                covered_patients += bool(achieved)
        return covered_patients, min(fractions) if fractions else Fraction(1)

    def remember(rows, failed):
        nonlocal best_partial, best_failed
        if (len(rows) > len(best_partial) or
                (fairness_stage and len(rows) == len(best_partial) and
                 fairness_key(rows) > fairness_key(best_partial))):
            previous_count = len(best_partial)
            best_partial, best_failed = list(rows), list(failed)
            if checkpoint and len(rows) > max(previous_count, len(data.get('searchHint') or [])):
                # Send a complete, independently auditable subset from ONE
                # master assignment before the next potentially costly solve.
                # stdout is a private pipe to Go, not a log or persistent file.
                payload = dict(appointments=best_partial, scheduledCount=len(rows),
                               unscheduledCount=expected-len(rows), optimizerStatus='FEASIBLE',
                               fullStatus='UNKNOWN', searchPhase='segment-checkpoint',
                               modelSeconds=built-began, solveSeconds=time.monotonic()-built,
                               bestObjectiveBound=partial_upper if max_partial else expected, dateRounds=rounds, dateCuts=cuts,
                               segmentMerge=merge_stats, segmentLinks=link_stats, segmentFrequency=frequency_stats,
                               segmentPortfolio=portfolio)
                print('SEGMENT_CHECKPOINT '+json.dumps(payload, ensure_ascii=False), flush=True)

    attempts = 0
    while time.monotonic() < search_deadline:
        if fairness_stage and time.monotonic() >= fairness_deadline:
            break
        if (probe_deadline is not None and target_stage == 'count'
                and time.monotonic() >= probe_deadline):
            # Remove the assumption, not the clinical constraints or cuts.
            # Previously validated daily subsets remain available as hints.
            master.clear_assumptions()
            target_stage = 'optimize'
            master.maximize(partial_objective)
            if trace:
                print('SEGMENT_COUNT_PROBE fallback=deadline', file=sys.stderr, flush=True)
                trace_metric('fallback', stage='optimize', elapsedSeconds=round(time.monotonic()-began, 3))
        if trim_heap is not None and (rounds or (target_first and attempts) or
                                      (count_probe and attempts and target_stage == 'optimize')):
            memory_sample('before-trim')
            if release_round or adaptive_workers:
                # All previous values/cores have already been copied into
                # output, cuts and hints. Nonactivated daily models can be
                # rebuilt from the same immutable domains; keep the exact
                # activated master constraints, cache and checkpoint intact.
                # Also release the prior native solver when the count probe
                # timed out without a first valid master assignment (rounds=0).
                # Otherwise its memory survives into the normal optimizer.
                # Adaptive mode keeps the chosen worker count when rebuilding
                # the solver after releasing the previous native search state.
                import gc
                daily_models.clear()
                daily = present = times = selectors = mapping = sub = None
                solver = cp_model.CpSolver()
                solver.parameters.num_search_workers = chosen_workers
                solver.parameters.random_seed = segment_seed
                if portfolio is not None:
                    configure_segment_portfolio(solver, portfolio_mode, portfolio)
                gc.collect()
            trim_heap(0)
            if release_round or adaptive_workers:
                memory_sample('after-release')
        before = memory_sample('before-master')
        if adaptive_workers:
            forecast = segment_worker_forecast(before[0] if before else None,last_before,last_peak)
            # Only downgrade, never interrupt a solve, never change the model.
            if chosen_workers == 4 and forecast is not None and forecast > 400*1024*1024:
                chosen_workers = 3
            solver.parameters.num_search_workers = chosen_workers
            memory_sample(f'workers-{chosen_workers}')
        left = search_deadline-time.monotonic()
        # An optimizing master can use its entire budget even after finding
        # an incumbent. Reserve time to validate exact daily schedules.
        master_budget = left-min(.7, left*.15) if max_partial else left
        if target_stage in ('covered', 'count'):
            # Reserve a bounded opportunity to relax the preference or
            # recover a smaller schedule; successful satisfaction rounds
            # finish immediately and leave time for exact day validation.
            target_fraction = .60 if count_target else .75
            master_budget = min(master_budget, max(.05, left*target_fraction))
            if probe_deadline is not None and target_stage == 'count':
                master_budget = min(master_budget, max(.001, probe_deadline-time.monotonic()))
        if fairness_stage:
            # Only secondary quality search is capped here; the earlier
            # cardinality search and its proven incumbent are not shortened.
            master_budget = min(master_budget, max(.001, fairness_deadline-time.monotonic()))
        solver.parameters.max_time_in_seconds = max(.001, master_budget)
        status = solver.solve(master)
        attempts += 1
        after = memory_sample('after-master')
        if adaptive_workers:
            last_before = before[0] if before else None
            last_peak = after[1] if after else None
        if trace:
            print(f'SEGMENT_MASTER round={rounds+1} stage={target_stage or "optimize"} budget={master_budget:.3f} left={left:.3f} status={solver.status_name(status)} elapsed={time.monotonic()-began:.3f} cuts={cuts} branches={solver.num_branches} conflicts={solver.num_conflicts}', file=sys.stderr, flush=True)
            trace_metric('master', round=rounds+1, stage=target_stage or 'optimize',
                         status=solver.status_name(status), budgetSeconds=round(master_budget, 3),
                         elapsedSeconds=round(time.monotonic()-began, 3), cuts=cuts)
        if status not in (cp_model.OPTIMAL, cp_model.FEASIBLE):
            if target_stage in ('covered', 'count') and status in (cp_model.UNKNOWN, cp_model.INFEASIBLE):
                master.clear_assumptions()
                if target_stage == 'covered':
                    target_stage = 'count'
                    master.add_assumption(target_gate)
                else:
                    target_stage = 'optimize'
                    master.maximize(partial_objective)
                continue
            if retain_partial and status in (cp_model.UNKNOWN, cp_model.INFEASIBLE) and best_partial:
                break
            raise RuntimeError(f'segment-date master {solver.status_name(status)} rounds={rounds} cuts={cuts}')
        rounds += 1
        if trace:
            chosen_count = int(solver.value(total_selected)) if max_partial else expected
            print(f'SEGMENT_MASTER_SELECTED round={rounds} count={chosen_count} upper={partial_upper if max_partial else expected}', file=sys.stderr, flush=True)
            trace_metric('selection', round=rounds, selected=chosen_count,
                         upper=partial_upper if max_partial else expected)
        output = []
        conflicts = 0
        chosen_all = []
        activate_days = []
        good_days = set()
        failed_days = []
        for d in by_day:
            chosen = tuple(opt for opt in day_options[d] if solver.boolean_value(options[opt][0]))
            chosen_all.extend(chosen)
            if d in activated:
                _, _, exact_times, _, _ = activated[d]
                for n, pid in {opt[:2] for opt in chosen}:
                    a, duration, _ = exact_times[n, pid]
                    stamp = datetime.combine(days[d], datetime.min.time()) + timedelta(minutes=origins[d]+solver.value(a)*unit)
                    output.append(dict(patientNumber=n, procedureId=pid, startAt=stamp.strftime(STAMP),
                                       endAt=(stamp+timedelta(minutes=duration*unit)).strftime(STAMP)))
                good_days.add(d)
                continue
            cache_key = (d, chosen)
            if cache_key in cache:
                output.extend(cache[cache_key])
                good_days.add(d)
                cache_hits += 1
                continue
            if d not in daily_models:
                daily_models[d] = build_day(d, by_day[d])
            daily, present, times, selectors, mapping = daily_models[d]
            left = search_deadline-time.monotonic()
            if left <= 0:
                if retain_partial:
                    failed_days.append((d, chosen))
                    conflicts += 1
                    # The master still contains a full assignment, but only
                    # independently solved days may be returned as a subset.
                    continue
                raise RuntimeError(f'segment-date deadline rounds={rounds} cuts={cuts}')
            selected_pairs = {opt[:2] for opt in chosen}
            daily.clear_assumptions()
            daily.add_assumptions([selectors[opt] for opt in chosen] +
                                  [v.Not() for k, v in present.items() if k not in selected_pairs])
            sub = cp_model.CpSolver()
            sub.parameters.num_search_workers = 1
            sub.parameters.max_time_in_seconds = min(1.0, left)
            substatus = sub.solve(daily)
            if substatus == cp_model.INFEASIBLE:
                core = sub.sufficient_assumptions_for_infeasibility()
                if not core:
                    raise RuntimeError('segment-date infeasible daily base model')
                master.add_bool_or([mapping[i].Not() if i >= 0 else mapping[-i-1] for i in core])
                cuts += 1
                conflicts += 1
                failed_days.append((d, chosen))
                if activate_conflicts:
                    activate_days.append(d)
                continue
            if substatus not in (cp_model.OPTIMAL, cp_model.FEASIBLE):
                if retain_partial and substatus == cp_model.UNKNOWN:
                    conflicts += 1
                    failed_days.append((d, chosen))
                    if activate_conflicts:
                        activate_days.append(d)
                    continue
                raise RuntimeError(f'segment-date day {d} {sub.status_name(substatus)} rounds={rounds} cuts={cuts}')
            rows = []
            for n, pid in selected_pairs:
                a, duration, _ = times[n, pid]
                stamp = datetime.combine(days[d], datetime.min.time()) + timedelta(minutes=origins[d]+sub.value(a)*unit)
                rows.append(dict(patientNumber=n, procedureId=pid, startAt=stamp.strftime(STAMP),
                                 endAt=(stamp+timedelta(minutes=duration*unit)).strftime(STAMP)))
            cache[cache_key] = rows
            output.extend(rows)
            good_days.add(d)
        if trace:
            trace_metric('validation', round=rounds, verified=len(output),
                         failed=len(failed_days), cuts=cuts,
                         elapsedSeconds=round(time.monotonic()-began, 3))
        if not conflicts:
            selected_count = int(solver.value(total_selected)) if max_partial else expected
            if len(output) != selected_count:
                raise RuntimeError('segment-date output count mismatch')
            if max_partial and len(best_partial) > len(output):
                # A previous set of fully validated days can be better
                # than a later time-limited master incumbent.
                output = list(best_partial)
                status = cp_model.FEASIBLE
            if (fair_tiebreak and not fairness_stage and len(output) == partial_upper and
                    search_deadline-time.monotonic() >= 2.5):
                # The incumbent is valid in the exact daily models. Preserve
                # it before asking for a better distribution at FIXED count.
                remember(output, [])
                fairness_objective, _ = patient_fair_objectives(
                    master, plans, counts, fixed_dates, covered, total_selected)
                master.clear_assumptions()
                master.add(total_selected == partial_upper)
                master.maximize(fairness_objective)
                fairness_stage = True
                # The probe deadline belongs to the primary target stage.
                # Do not let its fallback overwrite the fixed-count fairness
                # objective on a subsequent master round.
                target_stage = 'fairness'
                fairness_deadline = min(search_deadline-.35, time.monotonic()+2.0)
                master.clear_hints()
                for opt in chosen_all:
                    master.add_hint(options[opt][0], 1)
                if trace:
                    print('SEGMENT_FAIR_STAGE fixed_count=' + str(partial_upper),
                          file=sys.stderr, flush=True)
                    trace_metric('fairness', stage='fairness', selected=partial_upper,
                                 elapsedSeconds=round(time.monotonic()-began, 3))
                continue
            if fairness_stage:
                remember(output, [])
                if fairness_key(best_partial) > fairness_key(output):
                    output = list(best_partial)
                    status = cp_model.FEASIBLE
            memory_sample('after-days')
            output.sort(key=lambda r: (r['startAt'], r['patientNumber'], r['procedureId']))
            cardinality_optimal = max_partial and (
                ((target_first or count_target) and len(output)==partial_upper) or
                (status==cp_model.OPTIMAL and target_stage not in ('covered', 'count')))
            if count_target:
                search_phase = ('segment-count-probe-' if count_probe else 'segment-count-target-') + ('fairness' if fairness_stage else (target_stage or 'optimize'))
            elif target_first:
                search_phase = 'segment-target-partial-' + (target_stage or 'optimize')
            else:
                search_phase = 'segment-max-partial' if max_partial else 'segment-date-time'
            return dict(appointments=output, scheduledCount=len(output), unscheduledCount=expected-len(output),
                        optimizerStatus='OPTIMAL' if cardinality_optimal else 'FEASIBLE',
                        fullStatus='FEASIBLE' if len(output)==expected else 'UNKNOWN',
                        searchPhase=search_phase,
                        modelSeconds=built-began, solveSeconds=time.monotonic()-built,
                        bestObjectiveBound=(len(output) if cardinality_optimal else partial_upper) if max_partial else expected, dateRounds=rounds, dateCuts=cuts,
                        hybridCoverSegments=cover_segments, hybridCoverVariables=cover_variables,
                        dateCacheHits=cache_hits, dateActivated=len(activated), segmentMerge=merge_stats, segmentLinks=link_stats, segmentFrequency=frequency_stats,
                        segmentPortfolio=portfolio)
        if retain_partial:
            remember(output, failed_days)
            if time.monotonic() >= search_deadline:
                break
        if trace:
            print(f'SEGMENT_DAYS round={rounds} verified={len(output)} failed={len(failed_days)} conflicts={conflicts} cuts={cuts} activated={len(activated)} elapsed={time.monotonic()-began:.3f}', file=sys.stderr, flush=True)
        for d in activate_days:
            activated[d] = build_day(d, by_day[d], activate=True)
            if compact_storage:
                daily_models.pop(d, None)
        memory_sample('after-days')
        master.clear_hints()
        if reuse:
            # Keep both selected and unselected options on successful days
            # as advisory hints only. Leave conflicts unhinted; never freeze
            # a date or discard a feasible complete solution.
            selected = set(chosen_all)
            for d in good_days:
                for opt in day_options[d]:
                    master.add_hint(options[opt][0], int(opt in selected))
            for row in output:
                stamp = datetime.fromisoformat(row['startAt'])
                d = (stamp.date()-days[0]).days
                if d in activated:
                    v = activated[d][2][row['patientNumber'], row['procedureId']][0]
                    master.add_hint(v, (stamp.hour*60+stamp.minute-origins[d])//unit)
        else:
            for opt in chosen_all:
                master.add_hint(options[opt][0], 1)
    if retain_partial and best_partial:
        # Recover additional appointments only from the failed days of the
        # SAME master solution. Combining different rounds would violate
        # cross-day demand/frequency/spacing constraints.
        rows = list(best_partial)
        for i, (d, chosen) in enumerate(best_failed):
            left = deadline-time.monotonic()-.08
            if left < .05:
                break
            daily, present, times, selectors, _ = daily_models.get(d) or build_day(d, by_day[d])
            left = deadline-time.monotonic()-.08
            if left < .05:
                break
            subset = recover_daily_subset(daily, present, times, selectors, chosen,
                                          min(.35, left/max(1,len(best_failed)-i)))
            for n, pid, at, duration in subset:
                stamp = datetime.combine(days[d], datetime.min.time()) + timedelta(minutes=origins[d]+at*unit)
                rows.append(dict(patientNumber=n, procedureId=pid, startAt=stamp.strftime(STAMP),
                                 endAt=(stamp+timedelta(minutes=duration*unit)).strftime(STAMP)))
        rows.sort(key=lambda r: (r['startAt'], r['patientNumber'], r['procedureId']))
        if count_target:
            recovery_phase = ('segment-count-probe-recovery-' if count_probe
                              else 'segment-count-target-recovery-') + (target_stage or 'optimize')
        elif target_first:
            recovery_phase = 'segment-target-recovery-' + (target_stage or 'optimize')
        else:
            recovery_phase = 'segment-date-partial'
        return dict(appointments=rows, scheduledCount=len(rows), unscheduledCount=expected-len(rows),
                    optimizerStatus='FEASIBLE', fullStatus='FEASIBLE' if len(rows)==expected else 'UNKNOWN',
                    searchPhase=recovery_phase, modelSeconds=built-began,
                    solveSeconds=time.monotonic()-built, bestObjectiveBound=partial_upper if max_partial else expected,
                    dateRounds=rounds, dateCuts=cuts, dateCacheHits=cache_hits,
                    dateActivated=len(activated), segmentMerge=merge_stats, segmentLinks=link_stats, segmentFrequency=frequency_stats,
                    segmentPortfolio=portfolio)
    raise RuntimeError(f'segment-date deadline rounds={rounds} cuts={cuts}')
