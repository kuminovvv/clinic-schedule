import assert from "node:assert/strict"
import {appointmentsShareSchedulingScope} from "../src/entities/appointment/model/identity.ts"

const courseA = {patientNumber: 7, sourceCourseId: "course-a", sourcePlanId: "plan-a", sourcePlanDate: "2026-12-13"}
const sameCourse = {...courseA}
const otherCourse = {patientNumber: 7, sourceCourseId: "course-b", sourcePlanId: "plan-b", sourcePlanDate: "2026-12-13"}
const legacySamePlan = {patientNumber: 7, sourcePlanId: "plan-a", sourcePlanDate: "2026-12-13"}
const legacyOtherPlan = {patientNumber: 7, sourcePlanId: "plan-b", sourcePlanDate: "2026-12-13"}
const legacySameDate = {patientNumber: 7, sourcePlanDate: "2026-12-13"}
const legacyOtherDate = {patientNumber: 7, sourcePlanDate: "2026-12-14"}

assert.equal(appointmentsShareSchedulingScope(courseA, sameCourse), true)
assert.equal(appointmentsShareSchedulingScope(courseA, otherCourse), false)
assert.equal(appointmentsShareSchedulingScope(courseA, legacySamePlan), true)
assert.equal(appointmentsShareSchedulingScope(courseA, legacyOtherPlan), false)
assert.equal(appointmentsShareSchedulingScope(legacySameDate, {...legacySameDate}), true)
assert.equal(appointmentsShareSchedulingScope(legacySameDate, legacyOtherDate), false)
assert.equal(appointmentsShareSchedulingScope(courseA, {...sameCourse, patientNumber: 8}), false)
assert.equal(appointmentsShareSchedulingScope(courseA, {patientNumber: null, sourceCourseId: "course-b"}), true)

console.log("week-grid resize scope tests passed (course UUID, plan UUID fallback, legacy date fallback, patient isolation, shared appointments)")
