import os
import unittest
from unittest.mock import patch

from cpsat_window_repair import repair, repair_days
from test_cpsat_course import fixture


class WindowRepairTest(unittest.TestCase):
    def test_explicit_protected_session_is_immutable_during_repair(self):
        data = fixture(counts=(2,), stay=14)
        data["courseKey"] = data["startDate"]
        data["procedures"]["p0"]["room"] = "Dynamic Room"
        data["procedures"]["p0"]["minIntervalDays"] = 2
        protected = {"patientNumber": 1, "procedureId": "p0",
                     "startAt": "2026-10-22T09:00",
                     "endAt": "2026-10-22T09:50",
                     "sourcePlanDate": data["courseKey"], "room": "dynamic room"}
        data["occupied"] = [protected]
        original = {"patientNumber": 1, "procedureId": "p0",
                    "startAt": "2026-10-26T09:00", "endAt": "2026-10-26T09:50"}
        data["searchHint"] = [original]
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_MAX_ONLY": "1",
                                     "CLINIC_CP_SEARCH_NEIGHBORHOOD": "",
                                     "CLINIC_CP_SEARCH_ROOM_BOUNDS": "0",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "0",
                                     "CLINIC_CP_TIME_UNIT_MINUTES": "10"}):
            result = repair_days(data, lambda n, d: True)
        self.assertEqual(result["scheduledCount"], 2)
        self.assertEqual(len(result["appointments"]), 2)
        self.assertEqual(data["occupied"], [protected])
        self.assertTrue(all(a["startAt"][:10] >= "2026-10-24"
                            for a in result["appointments"]))
        self.assertEqual(data["plans"][0]["procedureCounts"]["p0"], 2)

    def test_ambiguous_protected_session_is_rejected(self):
        data = fixture(counts=(2,), stay=14)
        data["procedures"]["p0"]["room"] = "Room A"
        data["occupied"] = [{
            "patientNumber": 1, "procedureId": "p0",
            "room": "Room A", "startAt": "2026-10-22T09:00",
            "endAt": "2026-10-22T09:50", "sourcePlanDate": ""}]
        data["searchHint"] = [{"patientNumber": 1, "procedureId": "p0",
                              "startAt": "2026-10-26T09:00",
                              "endAt": "2026-10-26T09:50"}]
        with self.assertRaisesRegex(ValueError, "ambiguous"):
            repair_days(data, lambda n, d: True)

    def test_protected_room_mismatch_is_rejected(self):
        data = fixture(counts=(2,), stay=14)
        data["courseKey"] = data["startDate"]
        data["procedures"]["p0"]["room"] = "Room A"
        data["occupied"] = [{
            "patientNumber": 1, "procedureId": "p0",
            "room": "Room B", "startAt": "2026-10-22T09:00",
            "endAt": "2026-10-22T09:50", "sourcePlanDate": data["courseKey"]}]
        data["searchHint"] = [{"patientNumber": 1, "procedureId": "p0",
                              "startAt": "2026-10-26T09:00",
                              "endAt": "2026-10-26T09:50"}]
        with self.assertRaisesRegex(ValueError, "different room"):
            repair_days(data, lambda n, d: True)

    def test_linked_protected_appointment_is_rejected(self):
        data = fixture(counts=(1, 1), stay=14)
        data["courseKey"] = data["startDate"]
        data["plans"][0]["severity"] = "high"
        data["plans"][0]["procedurePrerequisites"] = {"p0": "p1"}
        data["procedures"]["p0"]["room"] = "Room A"
        data["procedures"]["p1"]["room"] = "Room B"
        data["procedures"]["p1"]["isRelaxing"] = True
        data["occupied"] = [{
            "patientNumber": 1, "procedureId": "p0",
            "room": "Room A", "startAt": "2026-10-22T09:00",
            "endAt": "2026-10-22T09:50", "sourcePlanDate": data["courseKey"]}]
        data["searchHint"] = [{"patientNumber": 1, "procedureId": "p1",
                              "startAt": "2026-10-23T09:00",
                              "endAt": "2026-10-23T09:50"}]
        with self.assertRaisesRegex(ValueError, "linked protected"):
            repair_days(data, lambda n, d: True)

    def test_frozen_dates_count_against_frequency_and_stay(self):
        data = fixture(counts=(2,), stay=7)
        data["procedures"]["p0"]["defaultWeeklyCount"] = 1
        fixed = {"patientNumber": 1, "procedureId": "p0",
                 "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T09:50"}
        data["searchHint"] = [fixed]
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_MAX_ONLY": "1",
                                     "CLINIC_CP_SEARCH_NEIGHBORHOOD": "",
                                     "CLINIC_CP_SEARCH_ROOM_BOUNDS": "0",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "0"}):
            result = repair(data, 1, 6)
        self.assertEqual(result["appointments"], [fixed])
        self.assertEqual(result["unscheduledCount"], 1)

    def test_window_can_add_session_without_moving_frozen_one(self):
        data = fixture(counts=(2,), stay=7)
        fixed = {"patientNumber": 1, "procedureId": "p0",
                 "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T09:50"}
        data["searchHint"] = [fixed]
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_MAX_ONLY": "1",
                                     "CLINIC_CP_SEARCH_NEIGHBORHOOD": "",
                                     "CLINIC_CP_SEARCH_ROOM_BOUNDS": "0",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "0"}):
            result = repair(data, 1, 1)
        self.assertEqual(result["scheduledCount"], 2)
        self.assertEqual(result["appointments"][0], fixed)
        self.assertEqual(result["appointments"][1]["startAt"][:10], "2026-10-23")

    def test_disjoint_days_preserve_middle_session_and_spacing(self):
        data = fixture(counts=(3,), stay=7)
        data["procedures"]["p0"].update(minIntervalDays=2, defaultWeeklyCount=3)
        fixed = {"patientNumber": 1, "procedureId": "p0",
                 "startAt": "2026-10-26T09:00", "endAt": "2026-10-26T09:50"}
        data["searchHint"] = [fixed]
        with patch.dict(os.environ, {"CLINIC_CP_SEARCH_MAX_ONLY": "1",
                                     "CLINIC_CP_SEARCH_NEIGHBORHOOD": "",
                                     "CLINIC_CP_SEARCH_ROOM_BOUNDS": "0",
                                     "CLINIC_CP_SEARCH_FULL_ONLY": "0"}):
            result = repair_days(data, lambda n, d: d in {0, 1, 5, 6})
        self.assertEqual(result["scheduledCount"], 3)
        self.assertIn(fixed, result["appointments"])
        self.assertEqual(result["appointments"][-1]["startAt"][:10], "2026-10-28")
