import type {Appointment} from "./types"

export type AppointmentIdentity = Pick<Partial<Appointment>, "sourceCourseId" | "sourcePlanId" | "sourcePlanDate">
export type AppointmentScopeRecord = AppointmentIdentity & Pick<Partial<Appointment>, "patientNumber">

/**
 * Compare the most specific identity both records can prove.
 *
 * Course UUIDs take precedence. A plan UUID is the compatibility key when one
 * of the records predates course UUIDs. The date is only a final fallback when
 * neither record has either UUID; a known UUID must never be matched to a
 * different or unidentified plan merely because the dates happen to match.
 */
export function sameAppointmentScope(left: AppointmentIdentity, right: AppointmentIdentity): boolean {
  if (left.sourceCourseId && right.sourceCourseId) {
    return left.sourceCourseId === right.sourceCourseId
  }

  if (left.sourcePlanId && right.sourcePlanId) {
    return left.sourcePlanId === right.sourcePlanId
  }

  if (!left.sourceCourseId && !right.sourceCourseId && !left.sourcePlanId && !right.sourcePlanId) {
    if (left.sourcePlanDate && right.sourcePlanDate) {
      return left.sourcePlanDate === right.sourcePlanDate
    }
    return !left.sourcePlanDate && !right.sourcePlanDate
  }

  return false
}

export const appointmentsShareSchedulingScope = (left: AppointmentScopeRecord, right: AppointmentScopeRecord) =>
  left.patientNumber == null || right.patientNumber == null ||
  (left.patientNumber === right.patientNumber && sameAppointmentScope(left, right))
