"""Focused tests for the separate compact mandatory model."""
import os
import unittest
from datetime import date
from unittest.mock import patch

from cpsat_compact import solve, released_neighborhood_series
import test_cpsat_course as legacy

fixture = legacy.fixture


class CompactSATTest(unittest.TestCase):
    def test_segment_budget_cap_is_independent_of_fixture_identity(self):
        from cpsat_compact import segment_date_budget_cap
        with patch.dict(os.environ, {
                'CLINIC_CP_BOUNDED50_RESEARCH_BUDGET':'120',
                'CLINIC_BOUNDED50_CASE':'',
                'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
                'CLINIC_CP_SEARCH_MAX_ONLY':'1'}):
            self.assertEqual(segment_date_budget_cap(), 120)
            os.environ['CLINIC_BOUNDED50_CASE'] = 'bounded50-error-24'
            self.assertEqual(segment_date_budget_cap(), 120)
            os.environ['CLINIC_CP_SEARCH_MAX_ONLY'] = '0'
            self.assertEqual(segment_date_budget_cap(), 120)
            os.environ['CLINIC_CP_SEARCH_MAX_ONLY'] = '1'
            os.environ['CLINIC_CP_BOUNDED50_RESEARCH_BUDGET'] = '60'
            self.assertEqual(segment_date_budget_cap(), 120)

    def test_segment_patient_fair_objective_is_lexicographic(self):
        from ortools.sat.python import cp_model
        from cpsat_segment_date_time import patient_fair_objectives

        model = cp_model.CpModel()
        demand = {1:4, 2:4, 3:2}
        plans = {n: dict(procedureIds=['p'], procedureCounts={'p': required})
                 for n, required in demand.items()}
        counts = {(n, 'p'): model.new_int_var(0, required, f'count_{n}')
                  for n, required in demand.items()}
        covered = []
        for n, required in demand.items():
            v = model.new_bool_var(f'covered_{n}')
            model.add(counts[n, 'p'] >= v)
            model.add(counts[n, 'p'] <= required*v)
            covered.append(v)
        total = sum(counts.values())
        model.add(total <= 5)
        _, objective = patient_fair_objectives(model, plans, counts, {}, covered, total)
        model.maximize(objective)
        solver = cp_model.CpSolver()
        solver.parameters.max_time_in_seconds = 2
        self.assertEqual(solver.solve(model), cp_model.OPTIMAL)
        self.assertEqual(solver.value(total), 5)
        # Every patient is covered; among five sessions, (2,2,1) uniquely
        # maximizes the exact worst fraction (1/2) over demands (4,4,2).
        self.assertEqual([solver.value(counts[n, 'p']) for n in sorted(demand)], [2,2,1])

    def test_segment_patient_fair_objective_includes_immutable_fixed_sessions(self):
        from ortools.sat.python import cp_model
        from cpsat_segment_date_time import patient_fair_objectives

        model = cp_model.CpModel()
        plans = {1: dict(procedureIds=['p'], procedureCounts={'p':1}),
                 2: dict(procedureIds=['p'], procedureCounts={'p':2})}
        counts = {(n,'p'):model.new_int_var(0,2,f'count_{n}') for n in plans}
        model.add(counts[1,'p'] <= 1)
        total = sum(counts.values())
        model.add(total == 1)
        _, objective = patient_fair_objectives(
            model, plans, counts, {(1,'p'):[0]}, [], total)
        model.maximize(objective)
        solver = cp_model.CpSolver()
        self.assertEqual(solver.solve(model), cp_model.OPTIMAL)
        # Patient 1 already has a protected appointment. Assign the sole
        # movable session to patient 2: 1/2 against 1/2, not 2/2 against 0/2.
        self.assertEqual(solver.value(counts[2,'p']), 1)

    def test_segment_portfolio_observation(self):
        from ortools.sat.python import cp_model
        from cpsat_segment_date_time import configure_segment_portfolio
        m = cp_model.CpModel()
        x = [m.new_bool_var(str(i)) for i in range(100)]
        for i in range(94):
            m.add(sum(x[i:i+7]) <= 2)
        m.add(sum(x) == 20)
        for mode in ('control','release','quick','lp-lite','release-quick','release-lp','quick-lp','combined'):
            samples = []
            solver = cp_model.CpSolver()
            solver.parameters.num_search_workers = 4
            solver.parameters.cp_model_presolve = False
            solver.parameters.max_time_in_seconds = 3
            configure_segment_portfolio(solver, mode, samples)
            if mode in ('lp-lite','release-lp','quick-lp','combined'):
                self.assertEqual(solver.parameters.cut_level,0)
            self.assertIn(solver.solve(m),(cp_model.OPTIMAL,cp_model.FEASIBLE))
            self.assertEqual(len(samples),1)
            self.assertEqual(samples[0]['workers'],4)
            self.assertEqual(len(samples[0]['full']),3)
            self.assertEqual(len(samples[0]['first']),1)
            if mode in ('lp-lite','release-lp','quick-lp','combined'):
                self.assertEqual(samples[0]['configuredCutLevel'],0)
            if mode in ('quick','release-quick','quick-lp','combined'):
                self.assertEqual(set(samples[0]['full']),{'default_lp','no_lp','quick_restart'})

    def test_frequency_windows_equivalence(self):
        from itertools import product
        from cpsat_segment_date_time import frequency_windows, compact_frequency_windows
        # Independently enumerate the old inequalities and all date selections,
        # including gaps, protected dates outside the candidate horizon and
        # multiple immutable sessions. Demand is the exact master equality.
        compared = 0
        for dates in ([0,1,2,3,4,5,6,7], [0,2,5,6,9,13], [1,4,8], []):
            for fixed in ([], [-4,0,8], [-1,1,1,9]):
                for weekly in (1,2,3,7):
                    for spacing in (1,2,3,7,9):
                        original = []
                        if fixed:
                            for start in sorted(set(dates) | set(fixed)):
                                group = tuple(d for d in dates if start <= d < start+7)
                                if group:
                                    original.append(('fixedWeekly', group, max(0, weekly-sum(start <= f < start+7 for f in fixed))))
                        for start in dates:
                            for kind, width, limit in (('weekly',7,weekly),('spacing',spacing,1)):
                                group = tuple(d for d in dates if start <= d < start+width)
                                if len(group) > limit:
                                    original.append((kind,group,limit))
                        self.assertEqual(original, frequency_windows(dates,fixed,weekly,spacing))
                        for demand in range(len(dates)+1):
                            stats = {k:dict(original=0,retained=0,trivial=0,dominated=0,spacingImplied=0)
                                     for k in ('fixedWeekly','weekly','spacing')}
                            reduced = compact_frequency_windows(original,demand,spacing,stats)
                            for row in stats.values():
                                self.assertEqual(row['original'],sum(row[k] for k in ('retained','trivial','dominated','spacingImplied')))
                            for bits in product((0,1), repeat=len(dates)):
                                if sum(bits) != demand:
                                    continue
                                chosen = {d for d,b in zip(dates,bits) if b}
                                feasible = lambda rows: all(sum(d in chosen for d in g)<=lim for _,g,lim in rows)
                                self.assertEqual(feasible(original),feasible(reduced),
                                                 (dates,fixed,weekly,spacing,demand,chosen))
                                compared += 1
        self.assertGreater(compared,10000)

    def test_segment_compact_frequency_preserves_constraints(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_MEMORY":"1",
                                     "CLINIC_CP_SEARCH_SEGMENT_COMPACT_FREQUENCY":"1"}):
            self.test_segment_compact_storage_preserves_constraints()
            self.test_segment_linked_fixed_pairs()

    def test_compact_link_projection(self):
        from itertools import product
        from ortools.sat.python import cp_model
        from cpsat_date_time import links
        # Enumerate presence assignments with shared preparations, alternative
        # choices, missing candidates, and both feasible and late preparations.
        scenarios = [
            ({'a':'p','b':'p'}, {}, ('p','q','a','b')),
            ({'a':'p'}, {'b':['p','q']}, ('p','q','a','b')),
            ({'a':'q'}, {'b':['p','q']}, ('p','a','b')),
            ({'a':'p'}, {'a':[],'b':['q','p']}, ('p','q','a','b')),
        ]
        for scalar, alternatives, ids in scenarios:
            plans = {1:dict(severity='high', procedurePrerequisites=scalar,
                            procedurePrerequisiteAlternatives=alternatives)}
            for starts in (None, {'p':0,'q':2,'a':4,'b':5},
                           {'p':6,'q':0,'a':3,'b':4}):
                for values in product((0,1), repeat=len(ids)):
                    statuses = []
                    for compact in (False, True):
                        m = cp_model.CpModel()
                        group = {(1,p):m.new_bool_var(p) for p in ids}
                        for p,v in zip(ids,values):
                            m.add(group[1,p] == v)
                        times = None if starts is None else {
                            (1,p):(m.new_int_var(starts[p],starts[p],p+'_start'),1,False)
                            for p in ids}
                        links(m,group,plans,times,compact_single=compact)
                        solver = cp_model.CpSolver()
                        solver.parameters.num_search_workers = 1
                        status = solver.solve(m)
                        self.assertIn(status,(cp_model.OPTIMAL,cp_model.INFEASIBLE))
                        statuses.append(status)
                    self.assertEqual(*statuses, msg=(scalar,alternatives,starts,values))

    def test_segment_compact_links_preserve_constraints(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_MEMORY":"1",
                                     "CLINIC_CP_SEARCH_SEGMENT_COMPACT_LINKS":"1"}):
            self.test_segment_compact_storage_preserves_constraints()
            self.test_segment_linked_fixed_pairs()

    def test_merge_segment_amos_exhaustive(self):
        from itertools import combinations, product
        from cpsat_segment_date_time import merge_segment_amos
        edges = list(combinations(range(4), 2))
        assignments = list(product((0,1), repeat=4))
        for mask in product((0,1), repeat=len(edges)):
            pairs = [e for e, selected in zip(edges, mask) if selected]
            for extra in ([], [(0,1,2)], [(0,1,2),(1,2),(1,1),(0,1,2)]):
                original = pairs + extra
                merged = merge_segment_amos(original)
                self.assertLessEqual(len(merged), len(original))
                for values in assignments:
                    self.assertEqual(all(sum(values[i] for i in g)<=1 for g in original),
                                     all(sum(values[i] for i in g)<=1 for g in merged))
        self.assertEqual(merge_segment_amos([(0,1),(1,2),(0,2)]), [(0,1,2)])
        self.assertEqual(merge_segment_amos([(0,1),(1,2)]), [(0,1),(1,2)])

    def test_segment_amo_merge_preserves_constraints(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_MEMORY":"1",
                                     "CLINIC_CP_SEARCH_SEGMENT_MERGE_AMO":"1"}):
            self.test_segment_compact_storage_preserves_constraints()

    def test_segment_worker_memory_forecast(self):
        from cpsat_segment_date_time import segment_worker_forecast
        mib=1024*1024
        self.assertIsNone(segment_worker_forecast((100,200,100*mib),None,None))
        self.assertIsNone(segment_worker_forecast(None,(100,200,100*mib),250*mib))
        self.assertAlmostEqual(segment_worker_forecast((110,240,120*mib),(100,200,100*mib),300*mib)/mib,408)
        self.assertAlmostEqual(segment_worker_forecast((90,180,120*mib),(100,200,100*mib),200*mib)/mib,240)

    def test_empty_course_returns_empty_schedule(self):
        data = fixture(counts=(0,), stay=1)
        result = solve(data)
        self.assertEqual(result["appointments"], [])
        self.assertEqual(result["scheduledCount"], 0)
        self.assertEqual(result["unscheduledCount"], 0)

    def test_optional_procedure_is_not_a_compact_mandatory_input(self):
        data = fixture(counts=(1,), stay=1)
        data["procedures"]["p0"]["isOptional"] = True
        with self.assertRaisesRegex(ValueError, "only mandatory appointments"):
            solve(data)

    def test_preview_off_grid_occupancy_protected_optional_and_absence(self):
        # Mirrors the disposable-PostgreSQL preview test's CP-SAT input.
        # The optional booking is immutable occupancy, never CP-SAT demand.
        data = fixture(counts=(1, 1), stay=2)
        data["startDate"] = "2099-02-02"
        for pid, room in (("p0", "room-a"), ("p1", "room-b")):
            data["procedures"][pid]["room"] = room
            data["procedures"][pid]["preparationMinutes"] = 0
        data["procedures"]["optional"] = {
            "durationMinutes": 30, "preparationMinutes": 0,
            "minIntervalDays": 1, "defaultWeeklyCount": 7,
            "isRelaxing": False, "isOptional": True, "room": "room-c",
        }
        data["absences"] = {"1": {"2099-02-02": True}}
        data["occupied"] = [
            {"startAt": "2099-02-03T09:05", "endAt": "2099-02-03T09:55",
             "patientNumber": None, "room": "room-a"},
            {"startAt": "2099-02-03T10:30", "endAt": "2099-02-03T16:00",
             "patientNumber": 999, "room": "room-a"},
            {"startAt": "2099-02-03T09:00", "endAt": "2099-02-03T11:00",
             "patientNumber": 999, "room": "room-b"},
            {"startAt": "2099-02-03T11:30", "endAt": "2099-02-03T16:00",
             "patientNumber": 999, "room": "room-b"},
            {"startAt": "2099-02-03T10:30", "endAt": "2099-02-03T11:00",
             "patientNumber": 1, "sourcePlanDate": "2099-02-02",
             "procedureId": "optional", "room": "room-c"},
        ]
        for packing in ("0", "1"):
            with self.subTest(packing=packing):
                with patch.dict(os.environ, {"CLINIC_CP_SEARCH_PACKING": packing}):
                    result = solve(data)
                self.assertEqual((result["scheduledCount"], result["unscheduledCount"]), (2, 0))
                starts = {slot["procedureId"]: slot["startAt"]
                          for slot in result["appointments"]}
                self.assertEqual(starts, {
                    "p0": "2099-02-03T10:00",
                    "p1": "2099-02-03T11:00",
                })

    def test_ten_minute_units_preserve_off_grid_occupancy(self):
        data = fixture(counts=(1, 1), stay=2)
        data["startDate"] = "2099-02-02"
        data["procedures"]["p0"].update(room="room-a", preparationMinutes=0)
        data["procedures"]["p1"].update(room="room-b", preparationMinutes=0)
        data["absences"] = {"1": {"2099-02-02": True}}
        data["occupied"] = [
            {"startAt": "2099-02-03T09:05", "endAt": "2099-02-03T09:55",
             "patientNumber": None, "room": "room-a"},
            {"startAt": "2099-02-03T10:30", "endAt": "2099-02-03T16:00",
             "patientNumber": 999, "room": "room-a"},
            {"startAt": "2099-02-03T09:00", "endAt": "2099-02-03T11:00",
             "patientNumber": 999, "room": "room-b"},
            {"startAt": "2099-02-03T11:30", "endAt": "2099-02-03T16:00",
             "patientNumber": 999, "room": "room-b"},
        ]
        with patch.dict(os.environ, {"CLINIC_CP_TIME_UNIT_MINUTES": "10",
                                    "CLINIC_CP_SEARCH_PACKING": "1"}):
            result = solve(data)
        self.assertEqual((result["scheduledCount"], result["unscheduledCount"]), (2, 0))
        starts = {slot["procedureId"]: slot["startAt"] for slot in result["appointments"]}
        self.assertEqual(starts, {"p0": "2099-02-03T10:00", "p1": "2099-02-03T11:00"})
        self.assertEqual(result["timeUnitMinutes"], 10)

    def test_ten_minute_units_reject_incompatible_duration_and_step(self):
        data = fixture(counts=(1,), stay=1)
        data["procedures"]["p0"].update(durationMinutes=35, preparationMinutes=0)
        with patch.dict(os.environ, {"CLINIC_CP_TIME_UNIT_MINUTES": "10"}):
            with self.assertRaisesRegex(ValueError, "duration is not divisible"):
                solve(data)
        data["procedures"]["p0"].update(durationMinutes=30)
        data["settings"]["timeStepMinutes"] = 15
        with patch.dict(os.environ, {"CLINIC_CP_TIME_UNIT_MINUTES": "10"}):
            with self.assertRaisesRegex(ValueError, "must divide the configured time step"):
                solve(data)

    def test_ten_minute_units_preserve_hints_and_quality(self):
        with patch.dict(os.environ, {"CLINIC_CP_TIME_UNIT_MINUTES": "10"}):
            self.test_quality_keeps_partial_assignments_and_compacts()

    def test_existing_rules(self):
        # Reuse the old solver's rule assertions against the new implementation.
        with patch("test_cpsat_course.solve", solve):
            for name in (
                "test_two_week_course_spread_and_compact",
                "test_absence_busy_and_weekly_limit",
                "test_existing_fixed_session_respected",
                "test_high_severity_relax_first",
                "test_same_room_cannot_be_double_booked",
            ):
                with self.subTest(rule=name):
                    getattr(legacy.CourseSATTest(name), name)()

    def test_existing_rules_with_packing(self):
        # Exercise the redundant connected-capacity bounds against the same
        # clinical/resource assertions, including fixed and external occupancy.
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_PACKING": "1"}):
            with patch("test_cpsat_course.solve", solve):
                for name in (
                    "test_two_week_course_spread_and_compact",
                    "test_absence_busy_and_weekly_limit",
                    "test_existing_fixed_session_respected",
                    "test_high_severity_relax_first",
                    "test_same_room_cannot_be_double_booked",
                ):
                    with self.subTest(rule=name):
                        getattr(legacy.CourseSATTest(name), name)()
            for name in (
                "test_alternative_preparations_have_distinct_witnesses",
                "test_rolling_week_includes_prior_fixed_days",
                "test_other_admission_and_global_midnight_block",
            ):
                with self.subTest(rule=name):
                    getattr(self, name)()

    def test_partial_is_not_full(self):
        data = fixture(counts=(3,), stay=4)
        data["procedures"]["p0"]["minIntervalDays"] = 4
        result = solve(data)
        self.assertEqual((result["scheduledCount"], result["unscheduledCount"]), (1, 2))

    def test_go_hint_is_advisory_and_respects_domain(self):
        data = fixture(counts=(1, 1, 1), stay=1)
        data["searchHint"] = [
            {"patientNumber": 1, "procedureId": "p0", "startAt": "2026-10-22T09:00"},
            {"patientNumber": 1, "procedureId": "p1", "startAt": "2026-10-22T09:00"},
            {"patientNumber": 1, "procedureId": "p2", "startAt": "2026-10-22T13:00"},
        ]
        result = solve(data)
        self.assertEqual(result["hintPlaced"], 2)
        self.assertEqual(result["searchPhase"], "hinted-maximize")
        self.assertEqual(result["scheduledCount"], 3)
        slots = sorted(result["appointments"], key=lambda r: r["startAt"])
        for prev, cur in zip(slots, slots[1:]):
            self.assertLessEqual(prev["endAt"], cur["startAt"])
        self.assertTrue(all(not ("13:00" <= s["startAt"][11:] < "14:00")
                            for s in slots))

    def test_large_infeasible_full_search_falls_back_to_partial(self):
        data = fixture(counts=(81,), stay=4)
        data["procedures"]["p0"]["minIntervalDays"] = 4
        result = solve(data)
        self.assertEqual((result["scheduledCount"], result["unscheduledCount"]), (1, 80))
        self.assertEqual(result["searchPhase"], "maximize")

    def test_neighborhood_preserves_frozen_slots(self):
        data = fixture(counts=(2, 1), stay=2)
        data["procedures"]["p0"]["room"] = "bath"
        data["procedures"]["p1"]["room"] = "massage"
        data["searchHint"] = [
            {"patientNumber": 1, "procedureId": "p0", "startAt": "2026-10-22T09:00"},
            {"patientNumber": 1, "procedureId": "p1", "startAt": "2026-10-22T10:00"},
        ]
        for phase in ("room-fixed", "room-times", "patient-dates"):
            with self.subTest(phase=phase), patch.dict(os.environ, {
                    "CLINIC_CP_SEARCH_NEIGHBORHOOD": phase,
                    "CLINIC_CP_SEARCH_FULL_ONLY": "0",
                    "CLINIC_CP_SEARCH_MAX_ONLY": "1",
                    # frozenDates counts actual equalities in the full
                    # model; sparse mode omits some of these variables.
                    "CLINIC_CP_SEARCH_SPARSE_FROZEN": "0"}):
                result = solve(data)
                self.assertEqual(result["scheduledCount"], 3)
                self.assertEqual(result["searchPhase"], phase)
                massage = next(s for s in result["appointments"] if s["procedureId"] == "p1")
                if phase != "patient-dates":
                    self.assertEqual(massage["startAt"][:10], "2026-10-22")
                    self.assertEqual(result["frozenDates"], 2)
                if phase == "room-fixed":
                    self.assertEqual(massage["startAt"], "2026-10-22T10:00")
                    self.assertEqual(result["frozenStarts"], 1)
                if phase == "patient-dates":
                    self.assertEqual(result["frozenDates"], 0)
        data["searchHint"][0]["startAt"] = "2026-10-22T09:03"
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_NEIGHBORHOOD": "room-fixed",
                                     "CLINIC_CP_SEARCH_SPARSE_FROZEN": "0"}):
            with self.assertRaisesRegex(ValueError, "fully representable"):
                solve(data)

    def test_proven_room_shortage_skips_impossible_full_search(self):
        data = fixture(counts=(81,), stay=1)
        data["procedures"]["p0"]["room"] = "bath"
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_ROOM_BOUNDS": "1",
                                    "CLINIC_CP_SEARCH_FULL_ONLY": "0"}):
            result = solve(data)
        self.assertEqual(result["scheduledCount"], 1)
        self.assertEqual(result["roomUpperCount"], 1)
        self.assertEqual(result["roomProvenShortage"], 80)
        self.assertEqual(result["fullStatus"], "NOT_RUN")

    def test_cached_room_caps_match_independent_bound(self):
        data = fixture(counts=(81,), stay=1)
        data["procedures"]["p0"]["room"] = "bath"
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_ROOM_BOUNDS": "0",
                                     "CLINIC_CP_SEARCH_CACHED_ROOM_CAPS": '{"bath":1}',
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "0"}):
            result = solve(data)
        self.assertEqual(result["scheduledCount"], 1)
        self.assertEqual(result["roomUpperCount"], 1)
        self.assertEqual(result["roomProvenShortage"], 80)
        self.assertEqual(result["fullStatus"], "NOT_RUN")
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_ROOM_BOUNDS": "0",
                                     "CLINIC_CP_SEARCH_CACHED_ROOM_CAPS": '{"bath":82}'}):
            with self.assertRaisesRegex(ValueError, "invalid cached room cap"):
                solve(data)

    def test_target_room_releases_linked_series_but_keeps_other_dates(self):
        data = fixture(counts=(2, 2, 1), stay=2)
        plan = data["plans"][0]
        plan.update(severity="high", procedurePrerequisites={"p1": "p0"})
        data["procedures"]["p0"].update(room="bath", isRelaxing=True)
        data["procedures"]["p1"]["room"] = "target"
        data["procedures"]["p2"]["room"] = "other"
        data["searchHint"] = [
            {"patientNumber": 1, "procedureId": "p0", "startAt": "2026-10-22T09:00"},
            {"patientNumber": 1, "procedureId": "p1", "startAt": "2026-10-22T10:00"},
            {"patientNumber": 1, "procedureId": "p2", "startAt": "2026-10-22T11:00"},
        ]
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_NEIGHBORHOOD": "room-target",
                                     "CLINIC_CP_SEARCH_TARGET_ROOMS": '["target"]',
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "0",
                                     "CLINIC_CP_SEARCH_MAX_ONLY": "1",
                                     "CLINIC_CP_SEARCH_SPARSE_FROZEN": "0"}):
            result = solve(data)
        self.assertEqual(result["scheduledCount"], 5)
        self.assertEqual(result["frozenDates"], 2)
        other = next(s for s in result["appointments"] if s["procedureId"] == "p2")
        self.assertEqual(other["startAt"][:10], "2026-10-22")

    def test_strict_room_target_search_only_returns_a_larger_schedule(self):
        data = fixture(counts=(2, 2, 1), stay=2)
        data["procedures"]["p0"]["room"] = "bath"
        data["procedures"]["p1"]["room"] = "target"
        data["procedures"]["p2"]["room"] = "other"
        data["searchHint"] = [
            {"patientNumber": 1, "procedureId": "p0", "startAt": "2026-10-22T09:00"},
            {"patientNumber": 1, "procedureId": "p1", "startAt": "2026-10-22T10:00"},
            {"patientNumber": 1, "procedureId": "p2", "startAt": "2026-10-22T11:00"},
        ]
        options = {"CLINIC_CP_SEARCH_NEIGHBORHOOD": "room-target",
                   "CLINIC_CP_SEARCH_TARGET_ROOMS": '["target"]',
                   "CLINIC_CP_SEARCH_FULL_ONLY": "0",
                   "CLINIC_CP_SEARCH_MAX_ONLY": "1",
                   "CLINIC_CP_SEARCH_STRICT_IMPROVE": "1"}
        with patch.dict(os.environ, options):
            improved = solve(data)
        self.assertGreater(improved["scheduledCount"], len(data["searchHint"]))

        # If all requested sessions already exist, the strict neighborhood
        # has no valid result. The caller must retain its saved incumbent.
        data["searchHint"] = [
            {"patientNumber": r["patientNumber"], "procedureId": r["procedureId"],
             "startAt": r["startAt"]} for r in improved["appointments"]]
        with patch.dict(os.environ, options):
            with self.assertRaisesRegex(RuntimeError, "no incumbent"):
                solve(data)

    def test_sparse_frozen_neighborhood_keeps_linked_search_and_frozen_dates(self):
        data = fixture(counts=(2, 2, 1), stay=7)
        plan = data["plans"][0]
        plan.update(severity="high", procedurePrerequisites={"p1": "p0"})
        data["procedures"]["p0"].update(room="bath", isRelaxing=True)
        data["procedures"]["p1"]["room"] = "target"
        data["procedures"]["p2"]["room"] = "other"
        data["searchHint"] = [
            {"patientNumber": 1, "procedureId": "p0", "startAt": "2026-10-22T09:00"},
            {"patientNumber": 1, "procedureId": "p1", "startAt": "2026-10-22T10:00"},
            {"patientNumber": 1, "procedureId": "p2", "startAt": "2026-10-22T11:00"},
        ]
        for phase in ("room-target", "room-times", "patient-dates"):
            options = {
                "CLINIC_CP_SEARCH_NEIGHBORHOOD": phase,
                "CLINIC_CP_SEARCH_TARGET_ROOMS": '["target"]',
                "CLINIC_CP_SEARCH_FULL_ONLY": "0",
                "CLINIC_CP_SEARCH_MAX_ONLY": "1",
                "CLINIC_CP_TIME_UNIT_MINUTES": "10",
                "CLINIC_CP_SEARCH_PACKING": "1",
            }
            with self.subTest(phase=phase), patch.dict(os.environ, options):
                with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SPARSE_FROZEN": "0"}):
                    ordinary = solve(data)
                with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SPARSE_FROZEN": "1"}):
                    sparse = solve(data)
                self.assertEqual(sparse["scheduledCount"], ordinary["scheduledCount"])
                self.assertEqual(sparse["scheduledCount"], 5)
                self.assertTrue(sparse["sparseFrozen"])
                if phase != "patient-dates":
                    self.assertGreater(sparse["omittedDates"], 0)
                    self.assertLess(sparse["variables"], ordinary["variables"])
                    self.assertLess(sparse["frozenDates"], ordinary["frozenDates"])
                else:
                    # With only one incomplete patient, this neighborhood
                    # deliberately releases all their treatment series.
                    self.assertEqual(sparse["omittedDates"], 0)
                frozen = ("p2", "2026-10-22")
                for result in (ordinary, sparse):
                    if phase != "patient-dates":
                        self.assertIn(frozen, {(s["procedureId"], s["startAt"][:10])
                                               for s in result["appointments"]})
                    self.assertEqual(sum(s["procedureId"] == "p0" for s in result["appointments"]), 2)
                    self.assertEqual(sum(s["procedureId"] == "p1" for s in result["appointments"]), 2)
        # The model must never quietly drop an incumbent whose start is
        # absent from its allowed domain (including off-grid starts).
        data["searchHint"][2]["startAt"] = "2026-10-22T11:03"
        with patch.dict(os.environ, {**options,
                                     "CLINIC_CP_SEARCH_NEIGHBORHOOD": "room-target",
                                     "CLINIC_CP_SEARCH_SPARSE_FROZEN": "1"}):
            with self.assertRaisesRegex(ValueError, "fully representable"):
                solve(data)

    def test_near_full_requires_complete_demand_and_preserves_other_dates(self):
        import copy
        data = fixture(counts=(2, 1), stay=7)
        other = copy.deepcopy(data["plans"][0])
        other["patientNumber"] = 2
        data["plans"].append(other)
        full = solve(data)
        self.assertEqual(full["scheduledCount"], 6)
        rows = full["appointments"]
        removed = next(r for r in rows if r["patientNumber"] == 1)
        data["searchHint"] = [r for r in rows if r is not removed]
        other_dates = {(r["procedureId"], r["startAt"][:10]) for r in rows if r["patientNumber"] == 2}
        for phase in ("near-full-patient", "near-full-linked", "near-full-room"):
            with patch.dict(os.environ, {"CLINIC_CP_SEARCH_NEIGHBORHOOD": phase,
                                         "CLINIC_CP_SEARCH_SPARSE_FROZEN": "1",
                                         "CLINIC_CP_SEARCH_FULL_ONLY": "0", "CLINIC_CP_SEARCH_MAX_ONLY": "1"}):
                result = solve(data)
                self.assertEqual(result["scheduledCount"], 6)
                if phase == "near-full-patient":
                    self.assertEqual(other_dates, {(r["procedureId"], r["startAt"][:10])
                                                   for r in result["appointments"] if r["patientNumber"] == 2})

    def test_near_full_cover_and_strict_partial_are_separate(self):
        data = fixture(counts=(1,1), stay=1)
        for proc in data['procedures'].values():
            proc.update(room='shared',durationMinutes=30,preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00',end='10:00',breaks=[])
        data['searchHint']=[{'patientNumber':1,'procedureId':'p0','startAt':'2026-10-22T09:00'}]
        opts={'CLINIC_CP_SEARCH_NEIGHBORHOOD':'near-full-room',
              'CLINIC_CP_SEARCH_SPARSE_FROZEN':'1','CLINIC_CP_SEARCH_NEAR_FULL_COVER':'1',
              'CLINIC_CP_SEARCH_MAX_ONLY':'1','CLINIC_CP_SEARCH_FULL_ONLY':'0',
              'CLINIC_CP_TIME_UNIT_MINUTES':'10'}
        with patch.dict(os.environ,opts):
            r=solve(data)
            self.assertEqual(r['scheduledCount'],2)
            self.assertEqual(r['exactCoverRooms'],1)
            data['plans'][0]['procedureIds'].append('p2')
            data['plans'][0]['procedureCounts']['p2']=1
            data['procedures']['p2']=dict(data['procedures']['p1'])
            with patch.dict(os.environ,{'CLINIC_CP_SEARCH_NEAR_FULL_MAX':'1'}):
                r=solve(data)
                self.assertEqual(r['scheduledCount'],2)
                self.assertEqual(r['exactCoverRooms'],0)

    def test_near_full_keeps_protected_pair_and_weekly_capacity(self):
        data = fixture(counts=(1, 1), stay=14)
        data['plans'][0].update(severity='high', procedurePrerequisites={'p1':'p0'})
        for pid, proc in data['procedures'].items():
            proc.update(room=pid, durationMinutes=30, preparationMinutes=0,
                        defaultWeeklyCount=1, isRelaxing=pid=='p0')
        data['occupied'] = [
            dict(patientNumber=1, procedureId='p0', room='p0',
                 startAt='2026-10-22T09:00', endAt='2026-10-22T09:30'),
            dict(patientNumber=1, procedureId='p1', room='p1',
                 startAt='2026-10-22T09:30', endAt='2026-10-22T10:00'),
        ]
        data['searchHint'] = [dict(patientNumber=1, procedureId='p0',
                                   startAt='2026-10-29T09:00', endAt='2026-10-29T09:30')]
        opts = {'CLINIC_CP_SEARCH_NEIGHBORHOOD':'near-full-room',
                'CLINIC_CP_SEARCH_SPARSE_FROZEN':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
                'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_TIME_UNIT_MINUTES':'10',
                'CLINIC_CP_SECONDS':'3'}
        with patch.dict(os.environ, opts):
            result = solve(data)
        self.assertEqual(result['scheduledCount'], 2)
        prep = next(r for r in result['appointments'] if r['procedureId']=='p0')
        target = next(r for r in result['appointments'] if r['procedureId']=='p1')
        self.assertGreaterEqual(prep['startAt'][:10], '2026-10-29')
        self.assertEqual(prep['startAt'][:10], target['startAt'][:10])
        self.assertLessEqual(prep['endAt'], target['startAt'])

    def test_daily_pattern_cuts_preserve_time_feasible_optimum(self):
        data = fixture(counts=(1, 1, 1, 1), stay=1)
        for pid, proc in data["procedures"].items():
            proc.update(room=pid, durationMinutes=120, preparationMinutes=0)
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_DAILY_PATTERNS": "1",
                                     "CLINIC_CP_TIME_UNIT_MINUTES": "10",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "0",
                                     "CLINIC_CP_SEARCH_MAX_ONLY": "1"}):
            result = solve(data)
        self.assertEqual(result["scheduledCount"], 3)
        self.assertEqual(result["optimizerStatus"], "OPTIMAL")

    def test_quality_keeps_partial_assignments_and_compacts(self):
        data = fixture(counts=(2, 2), stay=2)
        data["plans"][0]["severity"] = "high"
        data["procedures"]["p0"]["isRelaxing"] = True
        data["plans"][0]["procedurePrerequisites"] = {"p1": "p0"}
        data["searchHint"] = [
            {"patientNumber": 1, "procedureId": "p0", "startAt": "2026-10-22T09:00"},
            {"patientNumber": 1, "procedureId": "p1", "startAt": "2026-10-22T11:00"},
            {"patientNumber": 1, "procedureId": "p0", "startAt": "2026-10-23T10:00"},
        ]
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_NEIGHBORHOOD": "quality-times",
                                    "CLINIC_CP_SEARCH_FULL_ONLY": "0",
                                    "CLINIC_CP_SEARCH_MAX_ONLY": "1"}):
            result = solve(data)
        self.assertEqual(result["scheduledCount"], 3)
        self.assertEqual(result["searchPhase"], "quality-times")
        self.assertEqual({(s["procedureId"], s["startAt"][:10]) for s in result["appointments"]},
                         {("p0", "2026-10-22"), ("p1", "2026-10-22"), ("p0", "2026-10-23")})
        first, second = result["appointments"][:2]
        self.assertEqual(first["procedureId"], "p0")
        self.assertEqual(first["endAt"], second["startAt"])

    def test_linked_search_releases_all_series_only_for_target_deficit_patients(self):
        procedures = {"a": {"room": "target"}, "b": {"room": "other"}, "c": {"room": "third"}}
        plans = [{"patientNumber": n, "procedureIds": ["a", "b", "c"],
                  "procedureCounts": {"a": 2, "b": 1, "c": 1}}
                 for n in (1, 2)]
        hints = {(1, "a", 0), (1, "b", 0), (1, "c", 0),
                 (2, "a", 0), (2, "a", 1), (2, "b", 0), (2, "c", 0)}
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_TARGET_ROOMS": '["target"]',
                                     "CLINIC_CP_SEARCH_LINKED_SEARCH": "1"}):
            self.assertEqual(released_neighborhood_series(plans, procedures, hints, "room-target"),
                             {(1, "a"), (1, "b"), (1, "c"), (2, "a")})

    def test_full_exact_cover_preserves_full_and_unsaturated_solutions(self):
        data = fixture(counts=(1, 1), stay=1)
        for proc in data["procedures"].values():
            proc.update(room="Shared", durationMinutes=30, preparationMinutes=0)
        for day in data["settings"]["workWeek"]:
            day.update(start="09:00", end="10:00", breaks=[])
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_EXACT_COVER": "1",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "1",
                                     "CLINIC_CP_TIME_UNIT_MINUTES": "10"}):
            full = solve(data)
            self.assertEqual(full["scheduledCount"], 2)
            self.assertEqual(full["exactCoverRooms"], 1)
            data["plans"][0]["procedureCounts"]["p1"] = 0
            slack = solve(data)
            self.assertEqual(slack["scheduledCount"], 1)
            self.assertEqual(slack["exactCoverRooms"], 0)

    def test_exact_grid_cover_and_medical_rules(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_EXACT_GRID": "1"}):
            self.test_full_exact_cover_preserves_full_and_unsaturated_solutions()
        data = fixture(counts=(1, 1, 1, 1), stay=1)
        plan = data["plans"][0]
        plan["severity"] = "high"
        for pid in ("p0", "p1"):
            data["procedures"][pid]["isRelaxing"] = True
        plan["procedurePrerequisites"] = {"p3": "p0"}
        plan["procedurePrerequisiteAlternatives"] = {"p2": ["p0", "p1"]}
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_EXACT_GRID": "1",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "1",
                                     "CLINIC_CP_TIME_UNIT_MINUTES": "10"}):
            result = solve(data)
        self.assertEqual(result["scheduledCount"], 4)
        self.assertGreater(result["exactGridOptions"], 0)
        slots = {s["procedureId"]: s for s in result["appointments"]}
        self.assertLessEqual(slots["p1"]["endAt"], slots["p2"]["startAt"])
        self.assertLessEqual(slots["p0"]["endAt"], slots["p3"]["startAt"])

    def test_day_quality_preserves_full_dates_and_distinct_prerequisites(self):
        data = fixture(counts=(1,1), stay=1)
        data['plans'][0]['severity'] = 'high'
        data['plans'][0]['procedurePrerequisites'] = {'p1':'p0'}
        data['procedures']['p0']['isRelaxing'] = True
        data['searchHint'] = [
            {'patientNumber':1,'procedureId':'p0','startAt':'2026-10-22T09:00'},
            {'patientNumber':1,'procedureId':'p1','startAt':'2026-10-22T11:00'},
        ]
        with patch.dict(os.environ, {'CLINIC_CP_SEARCH_NEIGHBORHOOD':'quality-times',
                                     'CLINIC_CP_SEARCH_DAY_QUALITY':'1', 'CLINIC_CP_SECONDS':'2',
                                     'CLINIC_CP_TIME_UNIT_MINUTES':'10'}):
            result = solve(data)
            self.assertEqual(result['scheduledCount'],2)
            self.assertEqual(result['searchPhase'],'day-quality')
            first,second = result['appointments']
            self.assertEqual(first['procedureId'],'p0')
            self.assertEqual(first['endAt'],second['startAt'])
            self.assertEqual(first['startAt'][:10],'2026-10-22')
            data['searchHint'].pop()
            with self.assertRaisesRegex(ValueError,'full date-fixed'):
                solve(data)

    def test_fixed_day_quality_counts_immutable_off_grid_session(self):
        data = fixture(counts=(1,), stay=1)
        data['procedures']['p0'].update(durationMinutes=30, preparationMinutes=0, room='a')
        data['procedures']['fixed'] = dict(data['procedures']['p0'], room='b')
        fixed = {'patientNumber':1,'procedureId':'fixed','room':'b',
                 'startAt':'2026-10-22T09:05','endAt':'2026-10-22T09:35'}
        data['occupied'] = [fixed]
        data['searchHint'] = [{'patientNumber':1,'procedureId':'p0','startAt':'2026-10-22T11:00'}]
        opts = {'CLINIC_CP_SEARCH_NEIGHBORHOOD':'quality-times',
                'CLINIC_CP_SEARCH_DAY_QUALITY':'1','CLINIC_CP_SECONDS':'2',
                'CLINIC_CP_TIME_UNIT_MINUTES':'10'}
        with patch.dict(os.environ, opts):
            with self.assertRaisesRegex(ValueError,'no protected'):
                solve(data)
            with patch.dict(os.environ, {'CLINIC_CP_SEARCH_FIXED_DAY_QUALITY':'1'}):
                result = solve(data)
                self.assertEqual(result['scheduledCount'],1)
                self.assertEqual(result['appointments'][0]['startAt'],'2026-10-22T09:40')
                self.assertEqual(data['occupied'], [fixed])
                data['procedures']['fixed']['isOptional'] = True
                with self.assertRaisesRegex(ValueError,'unsupported protected'):
                    solve(data)

    def test_sparse_quality_preserves_partial_assignments(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SPARSE_QUALITY": "1",
                                     "CLINIC_CP_TIME_UNIT_MINUTES": "10"}):
            self.test_quality_keeps_partial_assignments_and_compacts()

    def test_alternative_preparations_have_distinct_witnesses(self):
        data = fixture(counts=(1, 1, 1, 1), stay=1)
        plan = data["plans"][0]
        plan["severity"] = "high"
        for pid in ("p0", "p1"):
            data["procedures"][pid]["isRelaxing"] = True
        plan["procedurePrerequisites"] = {"p3": "p0"}
        plan["procedurePrerequisiteAlternatives"] = {"p2": ["p0", "p1"]}
        result = solve(data)
        self.assertEqual(result["scheduledCount"], 4)
        slots = {s["procedureId"]: s for s in result["appointments"]}
        self.assertLessEqual(slots["p1"]["endAt"], slots["p2"]["startAt"])
        self.assertLessEqual(slots["p0"]["endAt"], slots["p3"]["startAt"])
        plan["procedurePrerequisiteAlternatives"] = {"p2": ["p0"]}
        result = solve(data)
        self.assertEqual(result["scheduledCount"], 3)

    def test_rolling_week_includes_prior_fixed_days(self):
        data = fixture(counts=(2,), stay=7)
        data["procedures"]["p0"]["defaultWeeklyCount"] = 2
        data["occupied"] = [
            {"patientNumber": 1, "procedureId": "p0", "sourcePlanDate": "2026-10-22",
             "startAt": f"2026-10-{d}T09:00", "endAt": f"2026-10-{d}T09:50"}
            for d in (20, 21)
        ]
        result = solve(data)
        self.assertEqual(result["scheduledCount"], 2)
        self.assertTrue(all(date.fromisoformat(s["startAt"][:10]).day >= 27
                            for s in result["appointments"]))

    def test_other_admission_and_global_midnight_block(self):
        data = fixture(counts=(1,), stay=1)
        data["occupied"] = [
            {"patientNumber": 1, "procedureId": "p0", "sourcePlanDate": "2026-10-01",
             "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T16:00"},
            {"patientNumber": None, "startAt": "2026-10-21T23:00", "endAt": "2026-10-22T12:00"},
        ]
        result = solve(data)
        self.assertEqual(result["scheduledCount"], 1)
        self.assertGreaterEqual(result["appointments"][0]["startAt"], "2026-10-22T12:00")
        data["procedures"]["p0"]["room"] = "101"
        data["occupied"][0]["room"] = "101"
        self.assertEqual(solve(data)["scheduledCount"], 0)

    def test_date_time_full_and_fixed_guard(self):
        data = fixture(counts=(2, 2), stay=7)
        data["plans"][0]["severity"] = "high"
        data["procedures"]["p0"]["isRelaxing"] = True
        data["plans"][0]["procedurePrerequisites"] = {"p1": "p0"}
        data["absences"] = {"1": {"2026-10-22": True}}
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_DATE_TIME": "1", "CLINIC_CP_SECONDS": "5"}):
            result = solve(data)
            self.assertEqual(result["scheduledCount"], 4)
            self.assertEqual(result["searchPhase"], "date-time")
            self.assertGreaterEqual(result["dateRounds"], 1)
            for target in (s for s in result["appointments"] if s["procedureId"] == "p1"):
                self.assertTrue(any(s["procedureId"] == "p0" and
                    s["startAt"][:10] == target["startAt"][:10] and
                    s["endAt"] <= target["startAt"] for s in result["appointments"]))
            self.assertTrue(all(s["startAt"][:10] != "2026-10-22" for s in result["appointments"]))
            data["occupied"] = [{"patientNumber": 1, "procedureId": "p0",
                "startAt": "2026-10-23T09:00", "endAt": "2026-10-23T10:00"}]
            with self.assertRaisesRegex(ValueError, "fixed patient"):
                solve(data)

    def test_date_time_impossible_is_not_partial_success(self):
        data = fixture(counts=(2,), stay=1)
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_DATE_TIME": "1", "CLINIC_CP_SECONDS": "5"}):
            with self.assertRaisesRegex(RuntimeError, "INFEASIBLE"):
                solve(data)

    def test_segment_date_time_fragmented_rooms_and_prerequisites(self):
        data = fixture(counts=(2, 2, 1), stay=7)
        plan = data["plans"][0]
        plan.update(severity="high", procedurePrerequisiteAlternatives={"p1": ["p0", "p2"]})
        for pid in ("p0", "p2"):
            data["procedures"][pid]["isRelaxing"] = True
        for pid, proc in data["procedures"].items():
            proc.update(room="Room A" if pid != "p1" else "Room B", durationMinutes=30, preparationMinutes=0)
        data["procedures"]["p0"]["minIntervalDays"] = 2
        data["absences"] = {"1": {"2026-10-22": True}}
        data["occupied"] = [{"patientNumber": 999, "room": " room a ",
                             "sourcePlanDate": "2026-10-01", "startAt": "2026-10-23T09:20",
                             "endAt": "2026-10-23T11:10"}]
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_DATE_TIME": "1",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "1", "CLINIC_CP_TIME_UNIT_MINUTES": "10",
                                     "CLINIC_CP_SECONDS": "5"}):
            result = solve(data)
            self.assertEqual(result["scheduledCount"], 5)
            self.assertEqual(result["searchPhase"], "segment-date-time")
            rows = result["appointments"]
            for target in (r for r in rows if r["procedureId"] == "p1"):
                self.assertTrue(any(r["procedureId"] in ("p0", "p2") and
                                    r["startAt"][:10] == target["startAt"][:10] and
                                    r["endAt"] <= target["startAt"] for r in rows))
            self.assertTrue(all(r["startAt"][:10] != "2026-10-22" for r in rows))
            self.assertTrue(all(r["procedureId"] == "p1" or r["endAt"] <= "2026-10-23T09:20" or
                                r["startAt"] >= "2026-10-23T11:10" for r in rows))
            data["searchHint"] = rows[:-1]
            self.assertEqual(solve(data)["scheduledCount"], 5)
            data["occupied"].append({"patientNumber": 1, "procedureId": "p0", "room": "Room A",
                                     "startAt": "2026-10-23T09:00", "endAt": "2026-10-23T09:30"})
            with self.assertRaisesRegex(ValueError, "fixed patient"):
                solve(data)

    def test_segment_fixed_rolling_capacity_and_order(self):
        data = fixture(counts=(1, 1), stay=14)
        data['plans'][0]['severity'] = 'high'
        data['procedures']['p0'].update(isRelaxing=True, defaultWeeklyCount=1, minIntervalDays=2)
        data['procedures']['p1'].update(isRelaxing=False)
        data['occupied'] = [{'patientNumber': 1, 'procedureId': 'p0',
                             'sourcePlanDate': data['startDate'],
                             'startAt': '2026-10-22T10:00', 'endAt': '2026-10-22T10:50'}]
        with patch.dict(os.environ, {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME': '1',
                                     'CLINIC_CP_SEARCH_SEGMENT_FIXED': '1',
                                     'CLINIC_CP_SEARCH_FULL_ONLY': '1', 'CLINIC_CP_SECONDS': '5'}):
            result = solve(data)
            self.assertEqual(result['scheduledCount'], 2)
            relaxing = next(r for r in result['appointments'] if r['procedureId']=='p0')
            self.assertGreaterEqual(relaxing['startAt'][:10], '2026-10-29')
            normal = next(r for r in result['appointments'] if r['procedureId']=='p1')
            if normal['startAt'][:10] == '2026-10-22':
                self.assertGreaterEqual(normal['startAt'], '2026-10-22T10:50')
            data['plans'][0]['procedurePrerequisites'] = {'p1':'p0'}
            with self.assertRaisesRegex(ValueError, 'linked fixed patient'):
                solve(data)

    def test_segment_linked_fixed_pairs(self):
        data = fixture(counts=(1, 1, 1, 1), stay=14)
        plan = data['plans'][0]
        plan.update(severity='high', procedurePrerequisites={'p3':'p0'},
                    procedurePrerequisiteAlternatives={'p2':['p0','p1']})
        for pid, proc in data['procedures'].items():
            proc.update(isRelaxing=pid in ('p0','p1'), durationMinutes=30,
                        preparationMinutes=0, defaultWeeklyCount=1)
        def fixed(pid, at):
            return dict(patientNumber=1, procedureId=pid,
                        startAt=f'2026-10-22T{at}:00', endAt=f'2026-10-22T{at}:30')
        rows = [fixed('p0','09'),fixed('p1','10'),fixed('p2','11'),fixed('p3','12')]
        data['occupied'] = rows
        with patch.dict(os.environ, {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1',
                                     'CLINIC_CP_SEARCH_SEGMENT_FIXED':'1',
                                     'CLINIC_CP_SEARCH_SEGMENT_LINKED_FIXED':'1',
                                     'CLINIC_CP_SEARCH_FULL_ONLY':'1',
                                     'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2',
                                     'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
                                     'CLINIC_CP_SEARCH_SEGMENT_ACTIVATE':'1',
                                     'CLINIC_CP_SEARCH_SEGMENT_PARTIAL':'1',
                                     'CLINIC_CP_SECONDS':'5'}):
            result = solve(data)
            self.assertEqual(result['scheduledCount'],4)
            self.assertTrue(all(r['startAt'][:10] >= '2026-10-29' for r in result['appointments']))
            for pid in ('p2','p3'):
                target = next(r for r in result['appointments'] if r['procedureId']==pid)
                prep = next(r for r in result['appointments'] if r['procedureId']==('p1' if pid=='p2' else 'p0'))
                self.assertEqual(prep['startAt'][:10],target['startAt'][:10])
                self.assertLessEqual(prep['endAt'],target['startAt'])
            for invalid in ([rows[0],rows[2],rows[3]], [fixed('p0','15'),rows[3]], rows[2:]):
                data['occupied'] = invalid
                with self.assertRaisesRegex(ValueError,'distinct earlier protected preparation'):
                    solve(data)

    def test_segment_date_time_infeasible_master(self):
        data = fixture(counts=(2,), stay=1)
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_DATE_TIME": "1",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "1", "CLINIC_CP_SECONDS": "5"}):
            with self.assertRaisesRegex(RuntimeError, "INFEASIBLE"):
                solve(data)

    def test_segment_exact_day_conflict_cut_preserves_valid_selection(self):
        from cpsat_segment_date_time import solve_segment_date_time
        import time

        data = fixture(counts=(1,), stay=1)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=1,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30,
                                        preparationMinutes=0)
        # The master's total duration bound allows both appointments.
        # Neither of patient 1's two legal starts can coexist in the room
        # with patient 2's start. Only the exact daily model can reject both.
        entries = {(n, 'p0', 0): (None, None, 3, None, False) for n in (1, 2)}
        domains = {(1, 'p0', 0): [0, 4], (2, 'p0', 0): [2]}
        env = {'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL':'0',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2',
               'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'0',
               'CLINIC_CP_SEARCH_SEGMENT_COMPULSORY':'0',
               'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':''}
        for activate in ('0', '1'):
            with patch.dict(os.environ, dict(env, CLINIC_CP_SEARCH_SEGMENT_ACTIVATE=activate)):
                result = solve_segment_date_time(data, [date(2026, 10, 22)],
                                                  entries, domains, {0:540},
                                                  10, 5, 4, time.monotonic())
            self.assertEqual(result['scheduledCount'], 1)
            self.assertEqual(result['optimizerStatus'], 'OPTIMAL')
            self.assertGreaterEqual(result['dateCuts'], 1)
            self.assertGreaterEqual(result['dateRounds'], 2)
            self.assertEqual(result['dateActivated'], int(activate))
            self.assertIn(result['appointments'][0]['startAt'][11:], ('09:00', '09:20', '09:40'))


    def test_partial_series_capacity_exhaustive(self):
        from itertools import combinations
        from cpsat_segment_date_time import partial_series_capacity
        # All calendars on eight days, with two independently enforced
        # medical limits. Compare greedy capacity with exhaustive subsets.
        for mask in range(256):
            days = [d for d in range(8) if mask & (1 << d)]
            for gap in (1, 2, 3, 5, 8):
                for weekly in (1, 2, 3, 7):
                    best = 0
                    for k in range(len(days)+1):
                        if any(all(b-a >= gap for a,b in zip(s,s[1:])) and
                               all(s[i+weekly]-s[i]>=7 for i in range(len(s)-weekly))
                               for s in combinations(days,k)):
                            best = k
                    for required in (0, 1, 3, 8):
                        self.assertEqual(partial_series_capacity(days,required,gap,weekly),
                                         min(best,required))

    def test_segment_max_partial_count_and_coverage(self):
        data = fixture(counts=(2,), stay=2)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=2,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30, preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
               'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1', 'CLINIC_CP_WORKERS':'4',
               'CLINIC_CP_TIME_UNIT_MINUTES':'10', 'CLINIC_CP_SECONDS':'5'}
        with patch.dict(os.environ,env):
            result = solve(data)
            self.assertEqual(result['scheduledCount'],2)
            self.assertEqual(result['unscheduledCount'],1)
            self.assertEqual(result['optimizerStatus'],'OPTIMAL')
            self.assertEqual(result['fullStatus'],'UNKNOWN')
            self.assertEqual(result['searchPhase'],'segment-max-partial')
            self.assertEqual(result['bestObjectiveBound'],2)
            self.assertEqual({r['patientNumber'] for r in result['appointments']},{1,2})
            self.assertEqual(len({r['startAt'] for r in result['appointments']}),2)
            # Absence on both dates makes coverage of patient 2 impossible.
            # Coverage must remain soft and not sacrifice cardinality.
            data['absences'] = {'2':{'2026-10-22':True,'2026-10-23':True}}
            result = solve(data)
            self.assertEqual(result['scheduledCount'],2)
            self.assertEqual({r['patientNumber'] for r in result['appointments']},{1})
            with patch.dict(os.environ,{'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'0',
                                       'CLINIC_CP_SEARCH_FULL_ONLY':'1','CLINIC_CP_SEARCH_MAX_ONLY':'0'}):
                with self.assertRaisesRegex(RuntimeError,'INFEASIBLE'):
                    solve(data)

    def test_segment_max_partial_adaptive_workers_profile(self):
        data = fixture(counts=(2,), stay=2)
        data['procedures']['p0'].update(room='r', durationMinutes=30,
                                        preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1',
               'CLINIC_CP_SEARCH_FULL_ONLY':'0', 'CLINIC_CP_SEARCH_MAX_ONLY':'1',
               'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2',
               'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_PROFILE':'1',
               'CLINIC_CP_SEARCH_SEGMENT_ADAPTIVE_WORKERS':'1',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'0',
               'CLINIC_CP_WORKERS':'4', 'CLINIC_CP_TIME_UNIT_MINUTES':'10',
               'CLINIC_CP_SECONDS':'5'}
        with patch.dict(os.environ,env):
            result = solve(data)
        self.assertEqual(result['scheduledCount'],2)
        self.assertEqual(result['bestObjectiveBound'],2)
        self.assertEqual(result['searchPhase'],'segment-max-partial')

    def test_segment_max_partial_fixed_distinct_preparation(self):
        data = fixture(counts=(1,2,2), stay=14)
        data['plans'][0].update(severity='high', procedurePrerequisites={'p1':'p0','p2':'p0'})
        for pid, proc in data['procedures'].items():
            proc.update(room='shared', durationMinutes=20, preparationMinutes=10,
                        isRelaxing=pid=='p0', defaultWeeklyCount=1, minIntervalDays=2)
        data['occupied'] = [
            dict(patientNumber=1, procedureId='p0', room='shared',
                 startAt='2026-10-22T09:00', endAt='2026-10-22T09:30'),
            dict(patientNumber=1, procedureId='p1', room='shared',
                 startAt='2026-10-22T09:30', endAt='2026-10-22T10:00')]
        data['absences'] = {'1':{'2026-10-29':True}}
        with patch.dict(os.environ, {
                'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
                'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
                'CLINIC_CP_SEARCH_SEGMENT_FIXED':'1', 'CLINIC_CP_SEARCH_SEGMENT_LINKED_FIXED':'1',
                'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
                'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1','CLINIC_CP_WORKERS':'4',
                'CLINIC_CP_TIME_UNIT_MINUTES':'10','CLINIC_CP_SECONDS':'5'}):
            result = solve(data)
            self.assertEqual(result['scheduledCount'],2)
            self.assertEqual(result['bestObjectiveBound'],2)
            self.assertEqual(result['fullStatus'],'UNKNOWN')
            prep,target = result['appointments']
            self.assertEqual(prep['procedureId'],'p0')
            self.assertIn(target['procedureId'],('p1','p2'))
            self.assertGreaterEqual(prep['startAt'][:10],'2026-10-30')
            self.assertEqual(prep['startAt'][:10],target['startAt'][:10])
            self.assertLessEqual(prep['endAt'],target['startAt'])

    def test_segment_partial_target_fallbacks(self):
        data = fixture(counts=(2,), stay=2)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=2,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30, preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
               'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL_TARGET':'1',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1', 'CLINIC_CP_WORKERS':'4',
               'CLINIC_CP_TIME_UNIT_MINUTES':'10', 'CLINIC_CP_SECONDS':'5'}
        with patch.dict(os.environ,env):
            # A tight independently justified room cap permits both patients.
            with patch.dict(os.environ,{'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'{"r":2}'}):
                result = solve(data)
                self.assertEqual(result['searchPhase'],'segment-target-partial-covered')
                self.assertEqual(result['scheduledCount'],2)
                self.assertEqual(result['bestObjectiveBound'],2)
                self.assertEqual({r['patientNumber'] for r in result['appointments']},{1,2})
            # Without that cap the count-only relaxation overestimates;
            # both target stages must be reversible.
            with patch.dict(os.environ,{'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':''}):
                result = solve(data)
                self.assertEqual(result['searchPhase'],'segment-target-partial-optimize')
                self.assertEqual(result['scheduledCount'],2)
                self.assertEqual(result['bestObjectiveBound'],2)
                self.assertEqual(result['fullStatus'],'UNKNOWN')
                self.assertEqual({r['patientNumber'] for r in result['appointments']},{1,2})
            # If coverage is impossible at a tight target, preserve the
            # maximum count rather than requiring every patient to be treated.
            for plan in data['plans']:
                plan['stayDays'] = 1
                plan['procedureCounts']['p0'] = 1
            with patch.dict(os.environ,{'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'{"r":1}'}):
                result = solve(data)
                self.assertEqual(result['searchPhase'],'segment-target-partial-count')
                self.assertEqual(result['scheduledCount'],1)
                self.assertEqual(result['bestObjectiveBound'],1)
                self.assertEqual(result['fullStatus'],'UNKNOWN')

    def test_segment_partial_count_target_is_count_first(self):
        data = fixture(counts=(2,), stay=2)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=2,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30, preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
               'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET':'1',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1', 'CLINIC_CP_WORKERS':'4',
               'CLINIC_CP_TIME_UNIT_MINUTES':'10', 'CLINIC_CP_SECONDS':'5'}
        with patch.dict(os.environ,env):
            # A proven room cap makes the count target attainable. Coverage
            # is optimized only after the target count has been fixed.
            with patch.dict(os.environ,{'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'{"r":2}'}):
                result = solve(data)
                self.assertEqual(result['scheduledCount'],2)
                self.assertEqual(result['bestObjectiveBound'],2)
                self.assertEqual(result['optimizerStatus'],'OPTIMAL')
                self.assertEqual(result['searchPhase'],'segment-count-target-count')
                self.assertEqual({r['patientNumber'] for r in result['appointments']},{1,2})
            # Without a room cap, the count relaxation is a safe but loose
            # upper. The infeasible target must fall back to count-first
            # optimization rather than returning no schedule or fewer rows.
            with patch.dict(os.environ,{'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':''}):
                result = solve(data)
                self.assertEqual(result['scheduledCount'],2)
                self.assertEqual(result['bestObjectiveBound'],2)
                self.assertEqual(result['searchPhase'],'segment-count-target-optimize')
                self.assertEqual({r['patientNumber'] for r in result['appointments']},{1,2})

    def test_segment_count_probe_caps_first_master_and_preserves_fallback(self):
        from ortools.sat.python import cp_model
        data = fixture(counts=(2,), stay=2)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=2,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30, preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
               'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET':'1',
               'CLINIC_CP_SEARCH_SEGMENT_COUNT_PROBE':'1',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1', 'CLINIC_CP_WORKERS':'4',
               'CLINIC_CP_TIME_UNIT_MINUTES':'10', 'CLINIC_CP_SECONDS':'5'}
        original_solve = cp_model.CpSolver.solve
        master_budgets = []

        def observe_solver(solver, model, *args, **kwargs):
            if any(v.name == 'partial_count_target' for v in model.proto.variables):
                master_budgets.append(solver.parameters.max_time_in_seconds)
            return original_solve(solver, model, *args, **kwargs)

        with patch.dict(os.environ, env):
            # A provably reachable count is still accepted before fallback.
            with patch.dict(os.environ, {'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'{"r":2}'}):
                with patch.object(cp_model.CpSolver, 'solve', observe_solver):
                    result = solve(data)
                self.assertEqual(result['scheduledCount'], 2)
                self.assertEqual(result['searchPhase'], 'segment-count-probe-count')
                self.assertTrue(master_budgets)
                self.assertLess(master_budgets[0], 1.2)  # 20% of a 5s run
            # The target can overestimate; it must remain reversible.
            with patch.dict(os.environ, {'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':''}):
                result = solve(data)
                self.assertEqual(result['scheduledCount'], 2)
                self.assertEqual(result['searchPhase'], 'segment-count-probe-optimize')
                self.assertEqual({r['patientNumber'] for r in result['appointments']}, {1,2})
            # Even a target that times out before any master round must
            # release the previous native solver before normal optimization.
            # A forced UNKNOWN here is a time-budget outcome, not an
            # infeasibility proof and must not discard the attainable count.
            probe_instances, optimize_instances = [], []

            def timeout_first_probe(solver, model, *args, **kwargs):
                if any(v.name == 'partial_count_target' for v in model.proto.variables):
                    if model.proto.assumptions:
                        probe_instances.append(solver)
                        return cp_model.UNKNOWN
                    optimize_instances.append(solver)
                return original_solve(solver, model, *args, **kwargs)

            with patch.dict(os.environ, {'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'{"r":2}'}):
                with patch.object(cp_model.CpSolver, 'solve', timeout_first_probe):
                    result = solve(data)
                self.assertEqual(result['scheduledCount'], 2)
                self.assertEqual(result['searchPhase'], 'segment-count-probe-optimize')
                self.assertEqual(len(probe_instances), 1)
                self.assertTrue(optimize_instances)
                self.assertIsNot(probe_instances[0], optimize_instances[0])

    def test_segment_count_probe_global_deadline_after_daily_unknown(self):
        from ortools.sat.python import cp_model
        import time as actual_time
        from types import SimpleNamespace

        data = fixture(counts=(2,), stay=2)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=2,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30, preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
               'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET':'1',
               'CLINIC_CP_SEARCH_SEGMENT_COUNT_PROBE':'1',
               'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'{"r":2}',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1', 'CLINIC_CP_WORKERS':'4',
               'CLINIC_CP_TIME_UNIT_MINUTES':'10', 'CLINIC_CP_SECONDS':'5'}
        original_solve = cp_model.CpSolver.solve
        original_monotonic = actual_time.monotonic
        clock = SimpleNamespace(offset=0.)
        clock.monotonic = lambda: original_monotonic()+clock.offset
        master_assumptions = []
        delayed_day = [False]

        def observe(solver, model, *args, **kwargs):
            if any(v.name == 'partial_count_target' for v in model.proto.variables):
                master_assumptions.append(bool(model.proto.assumptions))
            elif model.proto.assumptions and not delayed_day[0]:
                # The first exact day is UNKNOWN, without an infeasibility
                # proof. Time has crossed the *global* 20% target deadline.
                delayed_day[0] = True
                clock.offset = 1.0
                return cp_model.UNKNOWN
            return original_solve(solver, model, *args, **kwargs)

        with patch.dict(os.environ, env):
            with patch('cpsat_segment_date_time.time', clock):
                with patch.object(cp_model.CpSolver, 'solve', observe):
                    result = solve(data)
        self.assertTrue(delayed_day[0])
        self.assertEqual(result['scheduledCount'], 2)
        self.assertEqual(result['searchPhase'], 'segment-count-probe-optimize')
        self.assertGreaterEqual(len(master_assumptions), 2)
        self.assertTrue(master_assumptions[0])
        self.assertFalse(master_assumptions[-1], 'timed-out target assumption must be cleared')

    def test_segment_fair_tiebreak_starts_only_after_valid_upper_bound(self):
        from ortools.sat.python import cp_model
        data = fixture(counts=(2,), stay=2)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=2,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30, preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
               'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET':'1',
               'CLINIC_CP_SEARCH_SEGMENT_COUNT_PROBE':'1',
               'CLINIC_CP_SEARCH_SEGMENT_FAIR_TIEBREAK':'1',
               'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'{"r":2}',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1', 'CLINIC_CP_WORKERS':'4',
               'CLINIC_CP_TIME_UNIT_MINUTES':'10', 'CLINIC_CP_SECONDS':'5'}
        original_solve = cp_model.CpSolver.solve
        master_fair_variables = []

        def observe(solver, model, *args, **kwargs):
            if any(v.name == 'partial_count_target' for v in model.proto.variables):
                master_fair_variables.append(any(v.name == 'partial_worst_patient_ratio'
                                                for v in model.proto.variables))
            return original_solve(solver, model, *args, **kwargs)

        with patch.dict(os.environ, env):
            with patch.object(cp_model.CpSolver, 'solve', observe):
                result = solve(data)
        self.assertEqual(result['scheduledCount'], 2)
        self.assertEqual(result['bestObjectiveBound'], 2)
        self.assertFalse(master_fair_variables[0], 'initial count solve must remain unchanged')
        self.assertIn(True, master_fair_variables[1:], 'secondary fairness stage must be reached')
        self.assertEqual(result['searchPhase'], 'segment-count-probe-fairness')

    def test_segment_fair_tiebreak_never_restricts_unattained_upper(self):
        from ortools.sat.python import cp_model
        data = fixture(counts=(2,), stay=2)
        data['plans'].append(dict(patientNumber=2, severity='medium', stayDays=2,
                                  procedureIds=['p0'], procedureCounts={'p0':1}))
        data['procedures']['p0'].update(room='r', durationMinutes=30, preparationMinutes=0)
        for day in data['settings']['workWeek']:
            day.update(start='09:00', end='09:30', breaks=[])
        env = {'CLINIC_CP_SEARCH_SEGMENT_DATE_TIME':'1', 'CLINIC_CP_SEARCH_FULL_ONLY':'0',
               'CLINIC_CP_SEARCH_MAX_ONLY':'1', 'CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL':'1',
               'CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET':'1',
               'CLINIC_CP_SEARCH_SEGMENT_COUNT_PROBE':'1',
               'CLINIC_CP_SEARCH_SEGMENT_FAIR_TIEBREAK':'1',
               'CLINIC_CP_SEARCH_CACHED_ROOM_CAPS':'',
               'CLINIC_CP_SEARCH_SEGMENT_REUSE':'2', 'CLINIC_CP_SEARCH_SEGMENT_MEMORY':'2',
               'CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND':'1', 'CLINIC_CP_WORKERS':'4',
               'CLINIC_CP_TIME_UNIT_MINUTES':'10', 'CLINIC_CP_SECONDS':'5'}
        original_solve = cp_model.CpSolver.solve
        observations = []

        def inspect(solver, model, *args, **kwargs):
            if any(v.name == 'partial_count_target' for v in model.proto.variables):
                observations.append(any(v.name == 'partial_worst_patient_ratio'
                                        for v in model.proto.variables))
            return original_solve(solver, model, *args, **kwargs)

        with patch.dict(os.environ, env):
            with patch.object(cp_model.CpSolver, 'solve', inspect):
                result = solve(data)
        self.assertEqual(result['scheduledCount'], 2)
        self.assertEqual(result['searchPhase'], 'segment-count-probe-optimize')
        self.assertTrue(observations)
        self.assertFalse(any(observations), 'cannot fix an unattained count upper')

    def test_segment_partial_target_preserves_fixed_pairs(self):
        with patch.dict(os.environ,{'CLINIC_CP_SEARCH_SEGMENT_PARTIAL_TARGET':'1'}):
            self.test_segment_max_partial_fixed_distinct_preparation()

    def test_segment_reuse_preserves_common_domains_and_medical_rules(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_REUSE": "1",
                                     "CLINIC_CP_SEARCH_SEGMENT_ACTIVATE": "1",
                                     "CLINIC_CP_SEARCH_SEGMENT_COMPULSORY": "1"}):
            self.test_segment_date_time_fragmented_rooms_and_prerequisites()
            self.test_segment_date_time_infeasible_master()

    def test_segment_compact_storage_preserves_constraints(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_REUSE": "2",
                                     "CLINIC_CP_SEARCH_SEGMENT_ACTIVATE": "1",
                                     "CLINIC_CP_SEARCH_SEGMENT_COMPULSORY": "1"}):
            self.test_segment_date_time_fragmented_rooms_and_prerequisites()
            self.test_segment_fixed_rolling_capacity_and_order()
            self.test_segment_date_time_infeasible_master()

    def test_segment_memory_compaction_preserves_constraints(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_MEMORY": "1",
                                     "CLINIC_CP_SEARCH_SEGMENT_PARTIAL": "1"}):
            self.test_segment_compact_storage_preserves_constraints()

    @unittest.skipUnless(os.name == 'posix', 'Linux allocator trial')
    def test_segment_round_release_preserves_constraints(self):
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_MEMORY": "2",
                                     "CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND": "1",
                                     "CLINIC_CP_WORKERS": "4",
                                     "CLINIC_CP_SEARCH_SEGMENT_PARTIAL": "1"}):
            self.test_segment_compact_storage_preserves_constraints()

    def test_segment_partial_recovery_keeps_only_selected_options(self):
        from ortools.sat.python import cp_model
        from cpsat_segment_date_time import recover_daily_subset
        m = cp_model.CpModel()
        present, times, selectors, intervals = {}, {}, {}, []
        for n in (1, 2, 3):
            v = m.new_bool_var(f'p{n}')
            t = m.new_int_var(0, 0, f't{n}')
            present[n, 'p'] = v
            times[n, 'p'] = (t, 3, False)
            selectors[n, 'p', 0, 0, 0] = v
            intervals.append(m.new_optional_fixed_size_interval_var(t, 3, v, f'i{n}'))
        m.add_no_overlap(intervals)
        chosen = [(1, 'p', 0, 0, 0), (2, 'p', 0, 0, 0)]
        m.add_assumptions([selectors[o] for o in chosen])
        self.assertEqual(cp_model.CpSolver().solve(m), cp_model.INFEASIBLE)
        recovered = recover_daily_subset(m, present, times, selectors, chosen, 1.0)
        self.assertEqual(len(recovered), 1)
        self.assertIn(recovered[0][0], (1, 2))
        self.assertEqual(cp_model.CpSolver().solve(m), cp_model.INFEASIBLE)

    def test_hybrid_exact_saturated_and_slack_rooms(self):
        from cpsat_segment_date_time import tiling_starts
        self.assertEqual(tiling_starts(0, 6, [("a", 3, [0, 1, 2, 3])]), {"a": [0, 3]})
        self.assertEqual(tiling_starts(0, 5, [("a", 3, [0, 1, 2])]), {"a": []})
        data = fixture(counts=(1, 1), stay=1)
        for proc in data["procedures"].values():
            proc.update(room="Shared", durationMinutes=30, preparationMinutes=0)
        for day in data["settings"]["workWeek"]:
            day.update(start="09:00", end="10:00", breaks=[])
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_SEGMENT_DATE_TIME": "1",
                                     "CLINIC_CP_SEARCH_SEGMENT_ACTIVATE": "1",
                                     "CLINIC_CP_SEARCH_SEGMENT_COMPULSORY": "1",
                                     "CLINIC_CP_SEARCH_HYBRID_EXACT": "1",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "1",
                                     "CLINIC_CP_TIME_UNIT_MINUTES": "10", "CLINIC_CP_SECONDS": "5"}):
            result = solve(data)
            self.assertEqual(result["scheduledCount"], 2)
            self.assertEqual(result["hybridCoverSegments"], 1)
            self.assertEqual([r["startAt"][11:] for r in result["appointments"]], ["09:00", "09:30"])
            data["plans"][0]["procedureCounts"]["p1"] = 0
            slack = solve(data)
            self.assertEqual(slack["scheduledCount"], 1)
            self.assertEqual(slack["hybridCoverSegments"], 0)
