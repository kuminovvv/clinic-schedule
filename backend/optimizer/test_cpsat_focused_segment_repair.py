from datetime import date, timedelta
import unittest

from cpsat_focused_segment_repair import repair
from test_cpsat_course import fixture


class FocusedRepairGenericInputTest(unittest.TestCase):
    def test_no_baked_in_course_size_patient_id_or_procedure_catalog(self):
        data = fixture(counts=(2,), stay=7)
        data["courseKey"] = data["startDate"]
        data["procedures"]["dynamic-procedure"] = data["procedures"].pop("p0")
        data["procedures"]["dynamic-procedure"]["room"] = "New Room"
        plan = data["plans"][0]
        plan["patientNumber"] = 73
        plan["procedureIds"] = ["dynamic-procedure"]
        plan["procedureCounts"] = {"dynamic-procedure": 2}
        plan["arrivalDate"] = data["startDate"]
        plan["departureDate"] = (date.fromisoformat(data["startDate"]) +
                                 timedelta(days=6)).isoformat()
        data["searchHint"] = [{
            "patientNumber": 73, "procedureId": "dynamic-procedure",
            "startAt": "2026-10-22T09:00", "endAt": "2026-10-22T09:50"
        }]
        result = repair(data, seconds=2)
        self.assertEqual(result["scheduledCount"], 2)
        self.assertEqual(result["unscheduledCount"], 0)
        self.assertEqual({a["patientNumber"] for a in result["appointments"]}, {73})
        self.assertEqual({a["procedureId"] for a in result["appointments"]},
                         {"dynamic-procedure"})


if __name__ == "__main__":
    unittest.main()
