import type {PatientCourseIdentity, PatientCourseOption} from "./appointment-dialog-types"

export const isConfirmedAdditionalCourse = (
    confirmed: boolean,
    identity: PatientCourseIdentity | undefined,
    course: PatientCourseOption | undefined,
): boolean => Boolean(confirmed && identity && course && identity.courseId === course.courseId && identity.planId === course.planId)

export const isOutsideCoursePeriod = (date: string, course: PatientCourseOption | undefined): boolean =>
    Boolean(course && (date < course.arrivalDate || date > course.departureDate))
