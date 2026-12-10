"""Small exact-count and rejection regressions for the independent grid model."""
import copy
import unittest
from datetime import date, timedelta

from cpsat_grid_exact import solve, validated_input


def fixture(plans, procedures, stay=1):
    first = date(2026, 12, 7)  # Monday
    return {
        "startDate": first.isoformat(), "courseKey": first.isoformat(),
        "settings": {"timeStepMinutes": 10, "workWeek": [
            {"weekday": d, "open": d <= 5, "start": "09:00", "end": "16:00",
             "breaks": [{"start": "13:00", "end": "14:00"}] if d <= 5 else []}
            for d in range(1, 8)]},
        "procedures": procedures,
        "plans": [dict(plan, stayDays=stay, arrivalDate=first.isoformat(),
                       departureDate=(first + timedelta(days=stay - 1)).isoformat())
                  for plan in plans],
        "occupied": [], "absences": {},
    }


def procedure(room, relaxing=False, gap=1, weekly=7):
    return {"room": room, "durationMinutes": 20, "preparationMinutes": 10,
            "isRelaxing": relaxing, "minIntervalDays": gap, "defaultWeeklyCount": weekly}


def plan(n, counts, severity="medium", prerequisites=None):
    return {"patientNumber": n, "severity": severity, "procedureIds": list(counts),
            "procedureCounts": counts, "procedurePrerequisites": prerequisites or {}}


def busy(room, a, z):
    return {"room": room, "patientNumber": 999, "sourcePlanDate": "2026-11-01",
            "startAt": "2026-12-07T" + a, "endAt": "2026-12-07T" + z}


class ExactGridTest(unittest.TestCase):
    def optimum(self, data, expected):
        result = solve(data, seconds=3, workers=1)
        self.assertEqual(result["optimizerStatus"], "OPTIMAL")
        self.assertEqual(result["maximum"], expected)
        self.assertEqual(result["scheduledCount"], expected)
        self.assertEqual(len(result["appointments"]), expected)
        return result["appointments"]

    def test_room_and_off_grid_occupancy(self):
        data = fixture([plan(1, {"a": 1}), plan(2, {"a": 1})], {"a": procedure("A")})
        data["occupied"] = [busy("A", "09:00", "09:55"), busy("A", "10:30", "16:00")]
        rows = self.optimum(data, 1)
        self.assertEqual(rows[0]["startAt"], "2026-12-07T10:00")
        self.assertEqual(rows[0]["endAt"], "2026-12-07T10:30")

    def test_patient_overlap_and_relaxing_first(self):
        data = fixture([plan(1, {"prep": 1, "target": 1}, "high", {"target": "prep"})],
                       {"prep": procedure("P", True), "target": procedure("T")})
        data["occupied"] = [busy("P", "09:00", "09:30"), busy("P", "10:00", "16:00"),
                            busy("T", "09:30", "10:00"), busy("T", "10:30", "16:00")]
        rows = self.optimum(data, 2)
        self.assertEqual([(r["procedureId"], r["startAt"][11:]) for r in rows],
                         [("prep", "09:30"), ("target", "10:00")])
        # Different rooms, but the same patient cannot fit two sessions in
        # the same sole window (including a normal unrelated procedure).
        data["plans"][0]["procedurePrerequisites"] = {}
        data["occupied"] = [busy(r, "09:00", "09:30") for r in ("P", "T")] + [
            busy(r, "10:00", "16:00") for r in ("P", "T")]
        self.optimum(data, 1)

    def test_distinct_preparation(self):
        data = fixture([plan(1, {"p": 2, "a": 1, "b": 1}, "high", {"a": "p", "b": "p"})],
                       {"p": procedure("P", True), "a": procedure("A"), "b": procedure("B")})
        data["procedures"]["a"]["defaultPrerequisiteId"] = "p"
        rows = self.optimum(data, 2)
        self.assertEqual(rows[0]["procedureId"], "p")
        self.assertLessEqual(rows[0]["endAt"], rows[1]["startAt"])

    def test_custom_calendar_grid_and_roomless_procedure(self):
        data = fixture([plan(1, {"a": 1}, "low")], {"a": procedure("")})
        data["courseKey"] = "course-2026-12"
        data["settings"]["workWeek"] = [
            {"weekday": d, "open": d == 1, "start": "08:35", "end": "17:05",
             "breaks": [{"start": "12:55", "end": "13:35"}] if d == 1 else []}
            for d in range(1, 8)]
        _, work, _, _, _, _ = validated_input(data, workday_relative_grid=True)
        self.assertEqual(work[1], [(0, 26), (30, 51)])
        data["settings"]["workWeek"] = [
            {"weekday": d, "open": d == 1, "start": "08:35", "end": "09:05", "breaks": []}
            for d in range(1, 8)]
        rows = self.optimum(data, 1)
        self.assertEqual(rows[0]["startAt"], "2026-12-07T08:35")
        self.assertEqual(rows[0]["endAt"], "2026-12-07T09:05")

        data["settings"]["workWeek"] = [
            {"weekday": d, "open": d == 1, "start": "08:35", "end": "09:45", "breaks": []}
            for d in range(1, 8)]
        data["occupied"] = [{"room": "", "patientNumber": None, "sourcePlanDate": "external",
                             "startAt": "2026-12-07T08:35", "endAt": "2026-12-07T09:15"}]
        rows = self.optimum(data, 1)
        self.assertEqual(rows[0]["startAt"], "2026-12-07T09:15")

    def test_unassigned_occupancy_is_global_even_when_a_room_is_named(self):
        for procedure_room, occupied_room in (("", ""), ("", "A"), ("B", "A")):
            with self.subTest(procedure_room=procedure_room, occupied_room=occupied_room):
                data = fixture([plan(1, {"a": 1}, "low")], {"a": procedure(procedure_room)})
                data["settings"]["workWeek"] = [
                    {"weekday": d, "open": d == 1, "start": "09:00", "end": "09:30", "breaks": []}
                    for d in range(1, 8)]
                data["occupied"] = [dict(busy(occupied_room, "09:00", "09:30"),
                                         patientNumber=None)]
                result = solve(data, seconds=3, workers=1)
                self.assertEqual(result["optimizerStatus"], "OPTIMAL")
                self.assertEqual(result["maximum"], 0)
                self.assertEqual(result["appointments"], [])

    def test_rolling_week_spacing_and_absence(self):
        data = fixture([plan(1, {"a": 5})], {"a": procedure("A", weekly=2)}, stay=7)
        rows = self.optimum(data, 2)
        self.assertNotEqual(rows[0]["startAt"][:10], rows[1]["startAt"][:10])
        data["procedures"]["a"]["defaultWeeklyCount"] = 7
        data["procedures"]["a"]["minIntervalDays"] = 3
        data["absences"] = {"1": {"2026-12-07": True, "2026-12-08": True}}
        self.optimum(data, 1)
        # A seven-day rolling limit must cross the calendar week boundary.
        data = fixture([plan(1, {"a": 5})], {"a": procedure("A", weekly=1)}, stay=14)
        data["absences"] = {"1": {d: True for d in (
            "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10",
            "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18")}}
        self.optimum(data, 1)

    def test_guard_rejections(self):
        data = fixture([plan(1, {"a": 1})], {"a": procedure("A")})
        bad = copy.deepcopy(data)
        bad["procedures"]["a"]["preparationMinutes"] = 15
        with self.assertRaisesRegex(ValueError, "divisible"):
            solve(bad)
        bad = copy.deepcopy(data)
        bad["occupied"] = [dict(busy("A", "09:00", "10:00"), sourcePlanDate=data["courseKey"])]
        with self.assertRaisesRegex(ValueError, "same-course occupancy"):
            solve(bad)
        bad = copy.deepcopy(data)
        bad["settings"]["workWeek"][0]["start"] = "17:05"
        with self.assertRaisesRegex(ValueError, "work window"):
            solve(bad)
        bad = copy.deepcopy(data)
        bad["procedures"]["b"] = procedure("a")
        with self.assertRaisesRegex(ValueError, "normalization"):
            solve(bad)
        bad = copy.deepcopy(data)
        bad["plans"][0]["arrivalDate"] = "2026-12-08"
        with self.assertRaisesRegex(ValueError, "stay dates"):
            solve(bad)


if __name__ == "__main__":
    unittest.main()
