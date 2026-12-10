import unittest
import os
from fractions import Fraction
from unittest.mock import patch

from cpsat_fairness import solve, ratio_scale, legal_domains
from cpsat_grid_exact import validated_input
from test_cpsat_grid_exact import fixture, plan, procedure


def row(n,pid,day,start="09:00",end="09:30"):
    return dict(patientNumber=n,procedureId=pid,
                startAt=day+"T"+start,endAt=day+"T"+end)


class FairnessTest(unittest.TestCase):
    def test_greedy_only_preserves_inventory_and_improves_exact_worst_ratio(self):
        data=fixture([plan(1,{"a":2}),plan(2,{"a":2})],{"a":procedure("A")},stay=2)
        data["searchHint"]=[row(1,"a",d) for d in ("2026-12-07","2026-12-08")]
        with patch.dict(os.environ,{"CLINIC_CP_FAIR_GREEDY_ONLY":"1",
                                    "CLINIC_CP_FAIR_GREEDY_SECONDS":"0.25"}):
            result=solve(data,("slots",),seconds=1,workers=1)
        self.assertEqual(result["scheduledCount"],2)
        self.assertEqual(result["optimizerStatus"],"IMPROVED")
        self.assertEqual(result["afterWorst"],"1/2")
        self.assertEqual(result["attempts"],[])
        self.assertEqual({r["startAt"] for r in result["appointments"]},
                         {r["startAt"] for r in data["searchHint"]})
        self.assertEqual({r["patientNumber"] for r in result["appointments"]},{1,2})

    def test_fixed_slots_balance_without_losing_count(self):
        data=fixture([plan(1,{"a":2}),plan(2,{"a":2})],{"a":procedure("A")},stay=2)
        data["searchHint"]=[row(1,"a",d) for d in ("2026-12-07","2026-12-08")]
        result=solve(data,("slots",),seconds=2,workers=1,concentration=True)
        self.assertEqual(result["scheduledCount"],2)
        self.assertEqual(result["afterWorst"],"1/2")
        self.assertEqual({r["patientNumber"] for r in result["appointments"]},{1,2})
        self.assertEqual({r["startAt"] for r in result["appointments"]},
                         {r["startAt"] for r in data["searchHint"]})
        self.assertEqual(result["attempts"][0]["status"],"OPTIMAL")

    def test_full_mode_can_move_to_another_day(self):
        data=fixture([plan(1,{"a":1,"b":1}),plan(2,{"a":1,"b":1})],
                     {"a":procedure("A"),"b":procedure("B")},stay=2)
        data["searchHint"]=[row(1,"a","2026-12-07"),
                            row(1,"b","2026-12-07","09:30","10:00")]
        data["absences"]={"2":{"2026-12-07":True}}
        result=solve(data,("slots","full"),seconds=2,workers=1)
        self.assertEqual(result["scheduledCount"],2)
        self.assertEqual(result["afterWorst"],"1/2")
        self.assertEqual(result["attempts"][0]["status"],"OPTIMAL")
        self.assertTrue(any(r["patientNumber"]==2 and r["startAt"].startswith("2026-12-08")
                            for r in result["appointments"]))

    def test_prerequisite_cannot_be_reused_or_removed(self):
        data=fixture([plan(1,{"p":1,"a":1},"high",{"a":"p"}),
                      plan(2,{"p":1,"a":1},"high",{"a":"p"})],
                     {"p":procedure("P",True),"a":procedure("A")})
        data["searchHint"]=[row(1,"p","2026-12-07"),
                            row(1,"a","2026-12-07","09:30","10:00")]
        result=solve(data,("slots",),seconds=2,workers=1)
        self.assertEqual(result["optimizerStatus"],"RETAINED")
        self.assertEqual(result["appointments"],data["searchHint"])

    def test_configured_time_step_and_work_week_are_supported(self):
        data=fixture([plan(1,{"a":1}),plan(2,{"a":1})],{"a":procedure("")},stay=1)
        data["settings"]["timeStepMinutes"]=5
        data["settings"]["workWeek"]=[
            {"weekday":d,"open":d==1,"start":"08:35","end":"17:05",
             "breaks":[{"start":"12:55","end":"13:35"}] if d==1 else []}
            for d in range(1,8)]
        data["searchHint"]=[row(1,"a","2026-12-07","08:35","09:05")]
        with patch.dict(os.environ,{"CLINIC_CP_TIME_UNIT_MINUTES":"5"}):
            result=solve(data,("slots",),seconds=1,workers=1)
        self.assertEqual(result["scheduledCount"],1)
        self.assertEqual(result["appointments"][0]["startAt"],"2026-12-07T08:35")

    def test_workday_relative_grid_and_global_unassigned_occupancy(self):
        data=fixture([plan(1,{"a":1})],{"a":procedure("")},stay=1)
        data["settings"]["timeStepMinutes"]=10
        data["settings"]["workWeek"]=[
            {"weekday":d,"open":d==1,"start":"08:35","end":"10:05","breaks":[]}
            for d in range(1,8)]
        data["occupied"]=[dict(room="A",patientNumber=None,sourcePlanDate="external",
                               startAt="2026-12-07T08:35",endAt="2026-12-07T09:05")]
        days,work,durations,busy,absences,_=validated_input(data,10,workday_relative_grid=True)
        domains=legal_domains(data,days,work,durations,busy,absences,10)
        self.assertNotIn(0,domains[(1,"a",0)])
        self.assertIn(3,domains[(1,"a",0)])

        data["searchHint"]=[row(1,"a","2026-12-07","09:05","09:35")]
        with patch.dict(os.environ,{"CLINIC_CP_TIME_UNIT_MINUTES":"10"}):
            result=solve(data,("slots",),seconds=1,workers=1)
        self.assertEqual(result["scheduledCount"],1)
        self.assertEqual(result["appointments"][0]["startAt"],"2026-12-07T09:05")

    def test_fairness_accepts_go_grid_at_non_midnight_aligned_opening(self):
        data=fixture([plan(1,{"a":1})],{"a":procedure("")},stay=1)
        data["settings"]["timeStepMinutes"]=10
        data["settings"]["workWeek"]=[
            {"weekday":d,"open":d==1,"start":"08:35","end":"10:05","breaks":[]}
            for d in range(1,8)]
        data["searchHint"]=[row(1,"a","2026-12-07","08:35","09:05")]
        with patch.dict(os.environ,{"CLINIC_CP_TIME_UNIT_MINUTES":"10"}):
            result=solve(data,("slots",),seconds=1,workers=1)
        self.assertEqual(result["scheduledCount"],1)
        self.assertEqual(result["appointments"][0]["startAt"],"2026-12-07T08:35")

    def test_exact_fraction_order(self):
        demands={1:249,2:250}
        s=ratio_scale(demands)
        fractions=sorted({Fraction(i,d) for d in demands.values() for i in range(d+1)})
        values=[int(f*s) for f in fractions]
        self.assertEqual(len(values),len(set(values)))


if __name__=="__main__":
    unittest.main()
