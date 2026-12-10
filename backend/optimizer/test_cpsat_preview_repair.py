import os
import copy
import unittest
from unittest.mock import patch

from cpsat_preview_repair import (repair, rank_patient_scopes, rank_resource_neighbor_scopes,
                                  rank_resource_neighbor_windows, _no_fairness_regression)
from test_cpsat_course import fixture


class PreviewRepairTest(unittest.TestCase):
    def test_neighbor_count_gain_can_transfer_without_worse_fairness(self):
        data = {"startDate": "2026-10-22", "plans": [
            {"patientNumber": n, "stayDays": 7, "procedureIds": ["p"], "procedureCounts": {"p": demand}}
            for n, demand in ((417, 6), (921, 3), (72, 3))],
            "procedures": {"p": {"room": "R"}}}
        a = lambda n, i: {"patientNumber": n, "procedureId": "p",
                          "startAt": f"2026-10-{22+i:02d}T09:00"}
        before = [a(n, i) for n, count in ((417, 3), (921, 1), (72, 1)) for i in range(count)]
        after = [a(n, i) for n, count in ((417, 2), (921, 3), (72, 1)) for i in range(count)]
        self.assertTrue(_no_fairness_regression(data, before, after))
        # The historic behavior is unchanged when the neighbor opt-in is off.
        data['searchHint'] = before
        with patch('cpsat_preview_repair.rank_resource_neighbor_windows', return_value=[]):
            with patch('cpsat_preview_repair.repair_days', return_value={
                    "appointments": after, "scheduledCount": len(after)}):
                with patch.dict(os.environ, {"CLINIC_CP_PREVIEW_REPAIR_NEIGHBORS": "0"}):
                    self.assertEqual(repair(data, .5)['scheduledCount'], len(before))
                with patch.dict(os.environ, {"CLINIC_CP_PREVIEW_REPAIR_NEIGHBORS": "1"}):
                    self.assertEqual(repair(data, .5)['scheduledCount'], len(after))

    def test_neighbor_transfer_rejects_worse_worst_patient_ratio(self):
        data = {"startDate": "2026-10-22", "plans": [
            {"patientNumber": n, "procedureIds": ["p"], "procedureCounts": {"p": 4}}
            for n in (417, 921)], "procedures": {"p": {"room": "R"}}}
        first = [{"patientNumber": n, "procedureId": "p"}
                 for n, k in ((417, 2), (921, 2)) for _ in range(k)]
        second = [{"patientNumber": n, "procedureId": "p"}
                  for n, k in ((417, 1), (921, 4)) for _ in range(k)]
        self.assertFalse(_no_fairness_regression(data, first, second))
        data['occupied'] = [{"patientNumber": 417, "procedureId": "p",
                             "sourcePlanDate": "2026-10-22"} for _ in range(4)]
        self.assertTrue(_no_fairness_regression(data, first, second))

    def test_neighbor_windows_honor_configured_workdays_and_arbitrary_ids(self):
        data = fixture(counts=(2,), stay=14)
        data["plans"][0]["patientNumber"] = 417
        second = copy.deepcopy(data["plans"][0])
        second["patientNumber"] = 921
        second["procedureCounts"]["p0"] = 1
        data["plans"].append(second)
        data["procedures"]["p0"]["room"] = "Shared Resource"
        for row in data["settings"]["workWeek"]:
            row["open"] = row["weekday"] == 6
        rows = [
            {"patientNumber": 417, "procedureId": "p0",
             "startAt": "2026-10-24T09:00", "endAt": "2026-10-24T09:50"},
            {"patientNumber": 921, "procedureId": "p0",
             "startAt": "2026-10-31T10:00", "endAt": "2026-10-31T10:50"}]
        scopes = rank_resource_neighbor_windows(data, rows)
        self.assertTrue(scopes)
        self.assertTrue(any(417 in group and 921 in group and lo <= 9 < lo+width
                            for group, lo, width in scopes))

    def test_neighbor_scopes_derive_competing_room_users_from_input(self):
        data = {"plans": [
            {"patientNumber": n, "procedureIds": [pid],
             "procedureCounts": {pid: count}}
            for n, pid, count in [
                (417, "therapy", 2), (921, "therapy", 2),
                (72, "therapy", 1), (503, "other", 4)]],
            "procedures": {"therapy": {"room": "New Shared Room"},
                           "other": {"room": "Unrelated"}}}
        placed = ([{"patientNumber": 417, "procedureId": "therapy"}] +
                  [{"patientNumber": 921, "procedureId": "therapy"}] * 2 +
                  [{"patientNumber": 72, "procedureId": "therapy"}] +
                  [{"patientNumber": 503, "procedureId": "other"}] * 4)
        self.assertEqual(rank_resource_neighbor_scopes(data, placed),
                         [frozenset({417, 921, 72})])
        # A proven-saturated room cannot drive speculative neighbor releases.
        self.assertEqual(rank_resource_neighbor_scopes(
            data, placed, {"new shared room": 4}), [])

    def test_ranks_shortages_from_arbitrary_patient_ids_and_rooms(self):
        data = {
            "plans": [
                {"patientNumber": number, "procedureIds": [pid],
                 "procedureCounts": {pid: demand}}
                for number, pid, demand in (
                    (417, "shared", 1), (901, "shared", 2),
                    (73, "shared", 1), (5, "isolated", 8))
            ],
            "procedures": {
                "shared": {"room": "Dynamic Room"},
                "isolated": {"room": "Special Room"},
            },
        }
        scopes = rank_patient_scopes(data, [])
        self.assertEqual(scopes[0], frozenset({417, 901, 73}))
        self.assertEqual(scopes[1], frozenset({5}))
        # Proved full capacity in the specialized room must not dominate the
        # search just because that patient has more impossible demand.
        self.assertEqual(rank_patient_scopes(
            data, [], {" SPECIAL ROOM ": 0}), [frozenset({417, 901, 73})])

    def test_renumbered_patient_is_scheduled_from_input(self):
        data = fixture(counts=(2,), stay=7)
        data["plans"][0]["patientNumber"] = 782
        original = {"patientNumber": 782, "procedureId": "p0",
                    "startAt": "2026-10-22T09:00",
                    "endAt": "2026-10-22T09:50"}
        data["searchHint"] = [original]
        with patch.dict(os.environ, {"CLINIC_CP_TIME_UNIT_MINUTES": "1",
                                     "CLINIC_CP_SEARCH_CACHED_ROOM_CAPS": ""}):
            result = repair(data, 2)
        self.assertEqual(result["scheduledCount"], 2)
        self.assertEqual({a["patientNumber"] for a in result["appointments"]}, {782})

    def test_rejects_increase_that_takes_another_patients_sessions(self):
        data = fixture(counts=(2,), stay=7)
        other = copy.deepcopy(data["plans"][0])
        other["patientNumber"] = 600
        data["plans"].append(other)
        first = {"patientNumber": data["plans"][0]["patientNumber"],
                 "procedureId": "p0", "startAt": "2026-10-22T09:00"}
        second = {"patientNumber": 600, "procedureId": "p0",
                  "startAt": "2026-10-22T09:50"}
        data["searchHint"] = [first, second]
        fake = [dict(second, startAt=f"2026-10-2{i}T09:50") for i in range(3, 6)]
        with patch("cpsat_preview_repair.repair_days", return_value={
                "appointments": fake, "scheduledCount": len(fake)}):
            result = repair(data, 1.5)
        self.assertEqual(result["appointments"], [first, second])
        self.assertEqual(result["optimizerStatus"], "RETAINED")

    def test_temporary_solver_configuration_does_not_leak(self):
        data = fixture(counts=(2,), stay=7)
        old = {"patientNumber": 1, "procedureId": "p0",
               "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T09:50"}
        data["searchHint"] = [old]
        isolated = {"CLINIC_CP_SEARCH_CACHED_ROOM_CAPS": '{"room": 99}',
                    "CLINIC_CP_SEARCH_MAX_ONLY": "custom",
                    "CLINIC_CP_SECONDS": "12"}
        with patch.dict(os.environ, isolated):
            with patch("cpsat_preview_repair.repair_days",
                       return_value={"appointments": [old], "scheduledCount": 1}):
                repair(data, 1.5)
            for key, value in isolated.items():
                self.assertEqual(os.environ[key], value)

    def test_local_repair_adds_missing_session_without_changing_input(self):
        data = fixture(counts=(2,), stay=7)
        original = {"patientNumber": 1, "procedureId": "p0",
                    "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T09:50"}
        data["searchHint"] = [original]
        with patch.dict(os.environ, {"CLINIC_CP_TIME_UNIT_MINUTES": "1",
                                     "CLINIC_CP_SEARCH_CACHED_ROOM_CAPS": ""}):
            result = repair(data, 2)
        self.assertEqual(result["scheduledCount"], 2)
        self.assertEqual(result["unscheduledCount"], 0)
        self.assertEqual(result["optimizerStatus"], "IMPROVED")
        self.assertEqual(data["searchHint"], [original])
        self.assertEqual(data["plans"][0]["procedureCounts"]["p0"], 2)

    def test_weekly_limit_is_preserved_across_windows(self):
        data = fixture(counts=(2,), stay=7)
        data["procedures"]["p0"]["defaultWeeklyCount"] = 1
        original = {"patientNumber": 1, "procedureId": "p0",
                    "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T09:50"}
        data["searchHint"] = [original]
        with patch.dict(os.environ, {"CLINIC_CP_TIME_UNIT_MINUTES": "1",
                                     "CLINIC_CP_SEARCH_CACHED_ROOM_CAPS": ""}):
            result = repair(data, 2)
        self.assertEqual(result["appointments"], [original])
        self.assertEqual(result["optimizerStatus"], "RETAINED")
