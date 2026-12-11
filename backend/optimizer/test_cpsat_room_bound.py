import unittest
from unittest.mock import patch

from cpsat_room_bound import room_bounds, room_pressure_order
from test_cpsat_course import fixture


class RoomBoundTest(unittest.TestCase):
    def test_pressure_priority_prefers_tight_low_volume_room(self):
        data = fixture(counts=(2, 1), stay=1)
        plan = data["plans"][0]
        tight = data["procedures"]["p0"]
        normal = data["procedures"]["p1"]
        tight.update(room="tight", durationMinutes=50, preparationMinutes=0)
        normal.update(room="normal", durationMinutes=120, preparationMinutes=0)
        data["occupied"] = [
            {"patientNumber": 999, "room": "tight",
             "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T12:00"},
            {"patientNumber": 999, "room": "tight",
             "startAt": "2026-10-22T14:00", "endAt": "2026-10-22T16:00"},
        ]
        groups = {
            "tight": [(plan, "p0", tight, 2, 50)],
            "normal": [(plan, "p1", normal, 1, 120)],
        }
        # The tight room has only 60 free minutes for 100 requested minutes;
        # the normal room has 360 free minutes for 120 requested minutes.
        # Priority must follow scarcity, not absolute requested workload.
        self.assertEqual(room_pressure_order(data, groups), ["tight", "normal"])

    def test_break_and_external_room_block(self):
        data = fixture(counts=(1, 1, 1, 1), stay=1)
        for p in data["procedures"].values():
            p.update(room="bath", durationMinutes=90, preparationMinutes=0)
        # Morning 240 min, afternoon 120: only 3 baths, not 4.
        row = room_bounds(data)[0]
        self.assertEqual((row["status"], row["maximum"], row["provenShortage"]),
                         ("OPTIMAL", 3, 1))
        data["occupied"] = [{"patientNumber": 999, "room": "BATH",
                             "startAt": "2026-10-22T09:00",
                             "endAt": "2026-10-22T12:00"}]
        row = room_bounds(data)[0]
        self.assertEqual((row["maximum"], row["provenShortage"]), (1, 3))

    def test_series_limits_and_absences(self):
        data = fixture(counts=(5,), stay=7)
        data["procedures"]["p0"].update(room="x", minIntervalDays=2,
                                        defaultWeeklyCount=2)
        self.assertEqual(room_bounds(data)[0]["maximum"], 2)
        data["absences"] = {"1": {"2026-10-22": True, "2026-10-23": True,
                                   "2026-10-26": True, "2026-10-27": True}}
        self.assertEqual(room_bounds(data)[0]["maximum"], 1)

    def test_budget_returns_only_completed_room_diagnostics(self):
        data = fixture(counts=(1, 1), stay=1)
        data["procedures"]["p0"].update(room="a")
        data["procedures"]["p1"].update(room="b")
        # The first room is solved; the shared deadline expires before the
        # second. No fabricated bound is returned for the unvisited room.
        with patch("cpsat_room_bound.time.monotonic", side_effect=[0, 0, 0, 2]):
            result = room_bounds(data, seconds=1)
        self.assertEqual(len(result), 1)
        self.assertEqual(result[0]["status"], "OPTIMAL")
        self.assertEqual(result[0]["maximum"], 1)
