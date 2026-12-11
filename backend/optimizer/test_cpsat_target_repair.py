import unittest

from cpsat_target_repair import solve
from test_cpsat_grid_exact import fixture, plan, procedure, busy


def row(pid, start, end):
    return {"patientNumber": 1, "procedureId": pid,
            "startAt": "2026-12-07T" + start, "endAt": "2026-12-07T" + end}


class TargetRepairTest(unittest.TestCase):
    def test_target_reached_with_distinct_prep_and_off_grid_block(self):
        data = fixture([plan(1, {"p": 1, "a": 1}, "high", {"a": "p"})],
                       {"p": procedure("P", True), "a": procedure("A")})
        data["searchHint"] = [row("p", "09:00", "09:30")]
        data["occupied"] = [busy("A", "09:00", "09:55"), busy("A", "10:30", "16:00")]
        result = solve(data, 2, ("room",), seconds=3, workers=1)
        self.assertIn(result["optimizerStatus"], ("OPTIMAL", "FEASIBLE"))
        self.assertEqual(result["scheduledCount"], 2)
        prep, target = result["appointments"]
        self.assertEqual(target["startAt"], "2026-12-07T10:00")
        self.assertLessEqual(prep["endAt"], target["startAt"])

    def test_infeasible_target_retains_incumbent(self):
        data = fixture([plan(1, {"a": 1, "b": 1})],
                       {"a": procedure("A"), "b": procedure("B")})
        data["occupied"] = [busy(r, "09:30", "16:00") for r in ("A", "B")]
        hint = [row("a", "09:00", "09:30")]
        data["searchHint"] = hint
        result = solve(data, 2, ("room", "full"), seconds=3, workers=1)
        self.assertEqual(result["optimizerStatus"], "RETAINED")
        self.assertEqual(result["appointments"], hint)
        self.assertEqual(result["scheduledCount"], 1)
        self.assertTrue(all(r["status"] == "INFEASIBLE" for r in result["attempts"]))

    def test_wrong_upper_rejected(self):
        data = fixture([plan(1, {"a": 1, "b": 1, "c": 1})],
                       {p: procedure(p) for p in ("a", "b", "c")})
        data["searchHint"] = [row("a", "09:00", "09:30")]
        with self.assertRaisesRegex(ValueError, "room upper"):
            solve(data, 2, ("full",), seconds=3, workers=1)

    def test_date_master_exact_target(self):
        data = fixture([plan(1, {"p": 1, "a": 1}, "high", {"a": "p"})],
                       {"p": procedure("P", True), "a": procedure("A")})
        data["searchHint"] = [row("p", "09:00", "09:30")]
        data["occupied"] = [busy("A", "09:00", "09:55"), busy("A", "10:30", "16:00")]
        result = solve(data, 2, ("date-master",), seconds=3, workers=1)
        self.assertEqual(result["scheduledCount"], 2)
        self.assertEqual(result["appointments"][1]["startAt"], "2026-12-07T10:00")

    def test_date_master_infeasible_preserves_hint(self):
        data = fixture([plan(1, {"a": 1, "b": 1})],
                       {"a": procedure("A"), "b": procedure("B")})
        data["occupied"] = [busy(r, "09:30", "16:00") for r in ("A", "B")]
        data["searchHint"] = [row("a", "09:00", "09:30")]
        result = solve(data, 2, ("date-master",), seconds=3, workers=1)
        self.assertEqual(result["appointments"], data["searchHint"])
        self.assertEqual(result["attempts"][0]["status"], "INFEASIBLE")

    def test_date_master_daily_conflict_core(self):
        # Both room quotas and every individual patient's daily pattern fit,
        # but two patients cannot both complete prep before target in the
        # same one-hour shared-room window. The daily subproblem must prove
        # this conflict and the unrestricted master must become infeasible.
        data = fixture([plan(n, {"p": 1, "a": 1}, "high", {"a": "p"})
                        for n in (1, 2)], {"p": procedure("P", True), "a": procedure("A")})
        data["occupied"] = [busy(r, "10:00", "16:00") for r in ("P", "A")]
        data["searchHint"] = [row("p", "09:00", "09:30"), row("a", "09:30", "10:00"),
                              dict(row("p", "09:30", "10:00"), patientNumber=2)]
        result = solve(data, 4, ("date-master",), seconds=3, workers=1)
        self.assertEqual(result["appointments"], data["searchHint"])
        self.assertEqual(result["attempts"][0]["status"], "INFEASIBLE")
        self.assertGreater(result["attempts"][0]["cuts"], 0)


if __name__ == "__main__":
    unittest.main()
