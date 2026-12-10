import unittest

from cpsat_joint_bound import joint_bound
from cpsat_room_bound import room_bounds
from test_cpsat_course import fixture


class JointBoundTest(unittest.TestCase):
    def test_patient_capacity_across_distinct_rooms(self):
        data = fixture(counts=(1, 1, 1, 1, 1), stay=1)
        for pid, p in data["procedures"].items():
            p.update(room=pid, durationMinutes=90, preparationMinutes=0)
        self.assertEqual(sum(r["maximum"] for r in room_bounds(data)), 5)
        self.assertEqual(joint_bound(data)["maximum"], 3)

    def test_room_and_patient_windows_must_intersect(self):
        data = fixture(counts=(1,), stay=1)
        data["procedures"]["p0"].update(room="a", durationMinutes=90, preparationMinutes=0)
        data["occupied"] = [{"patientNumber": 999, "room": "a",
                             "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T15:00"}]
        self.assertEqual(joint_bound(data)["maximum"], 0)

    def test_absences_and_distinct_preparation(self):
        data = fixture(counts=(1, 2, 2), stay=7)
        p = data["plans"][0]
        p.update(severity="high", procedurePrerequisites={"p1": "p0", "p2": "p0"})
        data["procedures"]["p0"]["isRelaxing"] = True
        self.assertEqual(joint_bound(data)["maximum"], 2)
        data["absences"] = {"1": {f"2026-10-{d}": True for d in range(22, 29)}}
        self.assertEqual(joint_bound(data)["maximum"], 0)

    def test_fixed_course_requires_separate_accounting(self):
        data = fixture(counts=(1,), stay=1)
        data["occupied"] = [{"patientNumber": 1, "procedureId": "p0",
                             "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T09:50"}]
        with self.assertRaisesRegex(ValueError, "fixed course"):
            joint_bound(data)

    def test_unicode_room_names_are_not_overmerged(self):
        data = fixture(counts=(1,), stay=1)
        second = dict(data["plans"][0])
        second["patientNumber"] = 2
        data["plans"].append(second)
        data["procedures"]["p0"].update(room="Straße", durationMinutes=240, preparationMinutes=0)
        data["procedures"]["p1"] = dict(data["procedures"]["p0"], room="STRASSE")
        data["plans"][0].update(procedureIds=["p0"], procedureCounts={"p0": 1})
        data["plans"][1].update(procedureIds=["p1"], procedureCounts={"p1": 1})
        self.assertEqual(joint_bound(data)["maximum"], 2)

    def test_empty_alternatives_keep_scalar_prerequisite(self):
        data = fixture(counts=(1, 1), stay=1)
        plan = data["plans"][0]
        plan["severity"] = "high"
        plan["procedurePrerequisites"] = {"p1": "p0"}
        plan["procedurePrerequisiteAlternatives"] = {"p1": []}
        data["procedures"]["p0"]["isRelaxing"] = True
        self.assertEqual(joint_bound(data)["maximum"], 2)

    def test_nonpositive_weekly_limit_uses_catalog_default(self):
        data = fixture(counts=(2,), stay=2)
        data["procedures"]["p0"]["defaultWeeklyCount"] = -1
        self.assertEqual(joint_bound(data)["maximum"], 2)

    def test_bound_does_not_require_grid_aligned_starts(self):
        data = fixture(counts=(1, 1), stay=1)
        data["procedures"]["p0"].update(room="a", durationMinutes=115, preparationMinutes=0)
        data["procedures"]["p1"].update(room="b", durationMinutes=125, preparationMinutes=0)
        self.assertEqual(joint_bound(data)["maximum"], 2)

    def test_daily_patterns_capture_relaxing_first(self):
        data = fixture(counts=(1, 1), stay=1)
        data["plans"][0]["severity"] = "high"
        data["procedures"]["p0"].update(room="a", isRelaxing=True)
        data["procedures"]["p1"].update(room="b", isRelaxing=False)
        data["occupied"] = [
            {"patientNumber": 999, "room": "a", "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T13:00"},
            {"patientNumber": 999, "room": "b", "startAt": "2026-10-22T14:00", "endAt": "2026-10-22T16:00"},
        ]
        self.assertEqual(joint_bound(data)["maximum"], 2)
        self.assertEqual(joint_bound(data, daily_patterns=True)["maximum"], 1)
