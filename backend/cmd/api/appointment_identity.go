package main

import "fmt"

// appointmentCourseScopePredicate compares the most specific identity shared
// by a stored appointment and the appointment being processed. UUIDs always
// outrank the legacy date key: when a course UUID is absent, a plan UUID is
// used; the date is only considered when both UUIDs are absent on both sides.
//
// The argument indexes are internal SQL placeholders supplied by callers.
func appointmentCourseScopePredicate(alias string, courseArg, planArg, dateArg int) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	course := fmt.Sprintf("$%d", courseArg)
	plan := fmt.Sprintf("$%d", planArg)
	date := fmt.Sprintf("$%d", dateArg)

	return fmt.Sprintf(`(
		(NULLIF(%[1]s::text,'') IS NOT NULL AND %[4]ssource_course_id=NULLIF(%[1]s::text,'')::uuid)
		OR (NULLIF(%[1]s::text,'') IS NOT NULL AND %[4]ssource_course_id IS NULL AND NULLIF(%[2]s::text,'') IS NOT NULL AND %[4]ssource_plan_id=NULLIF(%[2]s::text,'')::uuid)
		OR (NULLIF(%[1]s::text,'') IS NULL AND NULLIF(%[2]s::text,'') IS NOT NULL AND %[4]ssource_plan_id=NULLIF(%[2]s::text,'')::uuid)
		OR (NULLIF(%[1]s::text,'') IS NULL AND NULLIF(%[2]s::text,'') IS NULL AND %[4]ssource_course_id IS NULL AND %[4]ssource_plan_id IS NULL AND %[4]ssource_plan_date=NULLIF(%[3]s::text,'')::date)
		OR (NULLIF(%[1]s::text,'') IS NULL AND NULLIF(%[2]s::text,'') IS NULL AND NULLIF(%[3]s::text,'') IS NULL AND %[4]ssource_course_id IS NULL AND %[4]ssource_plan_id IS NULL AND %[4]ssource_plan_date IS NULL)
	)`, course, plan, date, prefix)
}
