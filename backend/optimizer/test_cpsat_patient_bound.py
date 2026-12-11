import unittest
from copy import deepcopy

from cpsat_patient_bound import daily_constraints, maximal_patterns, patient_bounds
from cpsat_combined_pattern_bound import combined_bound
from test_cpsat_course import fixture


def input_fixture(counts=(1,), stay=1):
    data = fixture(counts=counts, stay=stay)
    data["roomKeysCanonical"] = True
    return data


def morning_only(data):
    for day in data["settings"]["workWeek"]:
        day.update(end="13:00", breaks=[])


def maximum(data):
    result = patient_bounds(data)
    if result["status"] != "OPTIMAL":
        raise AssertionError(result)
    return result["maximum"]


class PatientBoundTest(unittest.TestCase):
    def test_unrestricted_minutes_allow_contiguous_off_grid(self):
        data = input_fixture((1, 1))
        morning_only(data)
        for pid, duration in (("p0", 115), ("p1", 125)):
            data["procedures"][pid].update(durationMinutes=duration, preparationMinutes=0)
        self.assertEqual(maximum(data), 2)

    def test_relaxing_first_and_external_room_blocks(self):
        data = input_fixture((1, 1))
        morning_only(data)
        data["plans"][0]["severity"] = "high"
        data["procedures"]["p0"].update(room="PREP", isRelaxing=True, durationMinutes=120, preparationMinutes=0)
        data["procedures"]["p1"].update(room="TARGET", durationMinutes=120, preparationMinutes=0)
        data["occupied"] = [
            {"patientNumber": 99, "room": "PREP", "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T11:00"},
            {"patientNumber": 99, "room": "TARGET", "startAt": "2026-10-22T11:00", "endAt": "2026-10-22T13:00"},
        ]
        self.assertEqual(maximum(data), 1)
        data["plans"][0]["severity"] = "medium"
        self.assertEqual(maximum(data), 2)

    def test_distinct_preparation_and_empty_alternatives_fallback(self):
        data = input_fixture((1, 1, 1))
        plan = data["plans"][0]
        plan.update(severity="high", procedurePrerequisites={"p1": "p0", "p2": "p0"},
                    procedurePrerequisiteAlternatives={"p1": []})
        data["procedures"]["p0"]["isRelaxing"] = True
        self.assertEqual(maximum(data), 2)
        data["absences"] = {"1": {"2026-10-22": True}}
        self.assertEqual(maximum(data), 0)

    def test_flexible_witness_matching(self):
        data = input_fixture((1, 1, 1, 1))
        for pid in ("p0", "p1"):
            data["procedures"][pid]["isRelaxing"] = True
        data["plans"][0].update(severity="high",
            procedurePrerequisiteAlternatives={"p2": ["p0", "p1"], "p3": ["p0"]})
        self.assertEqual(maximum(data), 4)

    def test_patient_independence_and_global_occupancy(self):
        data = input_fixture()
        morning_only(data)
        data["procedures"]["p0"].update(room="A", durationMinutes=240, preparationMinutes=0)
        other = deepcopy(data["plans"][0])
        other["patientNumber"] = 2
        data["plans"].append(other)
        self.assertEqual(maximum(data), 2)
        data["occupied"] = [{"patientNumber": None, "startAt": "2026-10-22T11:00",
                             "endAt": "2026-10-22T11:01"}]
        self.assertEqual(maximum(data), 0)

    def test_rolling_week_spacing_and_absences(self):
        data = input_fixture((9,), stay=14)
        data["procedures"]["p0"].update(minIntervalDays=2, defaultWeeklyCount=2)
        self.assertEqual(maximum(data), 4)
        data["absences"] = {"1": {f"2026-10-{d}": True for d in range(22, 29)}}
        self.assertEqual(maximum(data), 2)
        data["procedures"]["p0"]["defaultWeeklyCount"] = -1
        self.assertEqual(maximum(data), 3)

    def test_fixed_course_rejected_and_external_admission_allowed(self):
        data = input_fixture()
        data["occupied"] = [{"patientNumber": 1, "room": "",
            "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T16:00"}]
        with self.assertRaisesRegex(ValueError, "fixed course"):
            patient_bounds(data)
        data["occupied"][0]["sourcePlanDate"] = "2026-10-01"
        self.assertEqual(maximum(data), 1)

    def test_rank_cuts_exact_for_fragmented_day(self):
        # Two 70-minute slots and three distinct 60-minute procedures.
        windows = (((0, 70), (80, 150)),) * 3
        cuts, duration = daily_constraints(windows, [60] * 3, 0)
        self.assertEqual(cuts, [((0, 1, 2), 2)])
        self.assertEqual(duration, 120)
        self.assertEqual(set(maximal_patterns(windows, [60] * 3, 0)), {3, 5, 6})

    def test_pattern_selectors_preserve_exact_patient_maximum(self):
        data = input_fixture((1, 1, 1))
        morning_only(data)
        for pid in data["procedures"]:
            data["procedures"][pid].update(durationMinutes=100, preparationMinutes=0)
        result = patient_bounds(data, pattern_model=True)
        self.assertEqual(result["status"], "OPTIMAL")
        self.assertEqual(result["maximum"], 2)

    def test_combined_room_patient_bound(self):
        data = input_fixture()
        morning_only(data)
        data["procedures"]["p0"].update(room="A", durationMinutes=240, preparationMinutes=0)
        other = deepcopy(data["plans"][0])
        other["patientNumber"] = 2
        data["plans"].append(other)
        result = combined_bound(data, seconds=2)
        self.assertEqual(result["status"], "OPTIMAL")
        self.assertEqual(result["independentPatientUpper"], 2)
        self.assertEqual(result["independentRoomUpper"], 1)
        self.assertEqual(result["maximum"], 1)
        impossible = combined_bound(data, seconds=2, decision_target=2)
        self.assertEqual(impossible["decisionStatus"], "INFEASIBLE")
        self.assertEqual(impossible["upper"], 1)
        self.assertIsNone(impossible["maximum"])
        possible = combined_bound(data, seconds=2, decision_target=1)
        self.assertEqual(possible["status"], "FEASIBLE")
        self.assertIsNone(possible["maximum"])

    def test_segment_coupling_respects_room_order(self):
        data = input_fixture((1, 1))
        data["plans"][0]["severity"] = "high"
        data["procedures"]["p0"].update(room="PREP", isRelaxing=True,
                                       durationMinutes=120, preparationMinutes=0)
        data["procedures"]["p1"].update(room="TARGET",
                                       durationMinutes=120, preparationMinutes=0)
        data["occupied"] = [
            {"patientNumber": 99, "room": "PREP",
             "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T13:00"},
            {"patientNumber": 99, "room": "TARGET",
             "startAt": "2026-10-22T14:00", "endAt": "2026-10-22T16:00"},
        ]
        result = combined_bound(data, seconds=2, segment_coupling=True)
        self.assertEqual(result["status"], "OPTIMAL")
        self.assertEqual(result["maximum"], 1)
        data["plans"][0]["severity"] = "medium"
        result = combined_bound(data, seconds=2, segment_coupling=True)
        self.assertEqual(result["status"], "OPTIMAL")
        self.assertEqual(result["maximum"], 2)

    def test_segment_coupling_strictly_strengthens_daily_patient_and_room_caps(self):
        data = input_fixture((1, 1))
        for day in data["settings"]["workWeek"]:
            day.update(start="09:00", end="12:00",
                       breaks=[{"start": "10:00", "end": "11:00"}])
        data["plans"][0].update(severity="high", procedurePrerequisites={"p1": "p0"})
        data["procedures"]["p0"].update(room="PREP", isRelaxing=True,
                                       durationMinutes=60, preparationMinutes=0)
        data["procedures"]["p1"].update(room="TARGET",
                                       durationMinutes=60, preparationMinutes=0)
        other = deepcopy(data["plans"][0])
        other["patientNumber"] = 2
        data["plans"].append(other)
        # Without segment synchronization, both independent daily patterns
        # fit, and each room can hold two treatments. In reality each paired
        # prep must occupy the morning, so only one pair can fit.
        loose = combined_bound(data, seconds=2)
        strong = combined_bound(data, seconds=2, segment_coupling=True)
        self.assertEqual(loose["status"], "OPTIMAL")
        self.assertEqual(loose["maximum"], 4)
        self.assertEqual(strong["status"], "OPTIMAL")
        self.assertEqual(strong["maximum"], 3)

    def test_order_window_cuts_strictly_strengthen_segment_coupling(self):
        data = input_fixture((1, 1))
        for day in data["settings"]["workWeek"]:
            day.update(start="09:00", end="11:00", breaks=[])
        data["plans"][0].update(severity="high", procedurePrerequisites={"p1": "p0"})
        data["procedures"]["p0"].update(room="PREP1", isRelaxing=True,
                                       durationMinutes=60, preparationMinutes=0)
        data["procedures"]["p1"].update(room="TARGET",
                                       durationMinutes=60, preparationMinutes=0)
        data["procedures"]["p2"] = dict(data["procedures"]["p0"], room="PREP2")
        other = deepcopy(data["plans"][0])
        other.update(patientNumber=2, procedureIds=["p2", "p1"],
                     procedureCounts={"p2": 1, "p1": 1},
                     procedurePrerequisites={"p1": "p2"})
        data["plans"].append(other)
        # Both targets must start at 10:00 or later when their preparation
        # is selected. Only one fits into the shared room's remaining hour.
        loose = combined_bound(data, seconds=2, segment_coupling=True)
        strong = combined_bound(data, seconds=2, segment_coupling=True, order_windows=True)
        self.assertEqual(loose["status"], "OPTIMAL")
        self.assertEqual(loose["maximum"], 4)
        self.assertEqual(strong["status"], "OPTIMAL")
        self.assertEqual(strong["maximum"], 3)


if __name__ == "__main__":
    unittest.main()
