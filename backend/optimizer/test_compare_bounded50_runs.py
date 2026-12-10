import json
import tempfile
import unittest
from pathlib import Path

from compare_bounded50_runs import compare


class CompareBounded50RunsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.base = Path(self.tmp.name)
        self.ref = [dict(case="bounded50-full-01", inputSHA256="a",
                         upperBound=2, mandatory=2, placed=2,
                         worstPatientPercent=50, patientCount=2,
                         coveredPatients=2)]
        self.fresh = [dict(case="bounded50-full-01", inputSHA256="a",
                           upperBound=2, mandatory=2, placed=2,
                           worstPatientPercent=50, validated=True,
                           fairness=dict(patients=[dict(placed=1, demand=2),
                                                   dict(placed=1, demand=2)]),
                           wallSeconds=1.0, peakMiB=12.0)]

    def write(self, name, data):
        path = self.base / name
        path.write_text(json.dumps(data), encoding="utf-8")
        return path

    def report(self):
        return compare(self.write("ref.json", self.ref),
                       self.write("full.json", self.fresh),
                       self.write("over.json", []))

    def test_equal_cardinality_and_fairness_meets_reference(self):
        report = self.report()
        self.assertEqual(report["atUpperBound"], 1)
        self.assertEqual(report["meetsReferenceCases"], 1)

    def test_fairness_regression_fails_even_at_upper(self):
        self.fresh[0]["worstPatientPercent"] = 25
        report = self.report()
        self.assertEqual(report["atUpperBound"], 1)
        self.assertEqual(report["fairnessRegressions"], ["bounded50-full-01"])
        self.assertEqual(report["meetsReferenceCases"], 0)

    def test_missing_appointment_cannot_pass(self):
        self.fresh[0]["placed"] = 1
        self.assertEqual(self.report()["avoidableMissing"], 1)
        self.assertEqual(self.report()["meetsReferenceCases"], 0)

    def test_changed_input_is_rejected(self):
        self.fresh[0]["inputSHA256"] = "other"
        with self.assertRaisesRegex(ValueError, "inputSHA256"):
            self.report()

    def test_duplicate_cases_are_rejected(self):
        self.fresh.append(self.fresh[0])
        with self.assertRaisesRegex(ValueError, "duplicate case"):
            self.report()

    def test_budget_violation_cannot_pass(self):
        self.fresh[0]["wallSeconds"] = 20.5
        report = self.report()
        self.assertEqual(report["budgetViolations"], ["bounded50-full-01"])
        self.assertEqual(report["meetsReferenceCases"], 0)


if __name__ == "__main__":
    unittest.main()
