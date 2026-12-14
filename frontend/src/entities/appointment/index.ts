export {
  APPOINTMENTS_STORAGE_KEY,
  loadAppointments,
  saveAppointments,
} from "./model/storage"
export type { AppointmentLoadResult } from "./model/storage"
export type { Appointment, AppointmentColor, AppointmentInput } from "./model/types"
export {appointmentsShareSchedulingScope, sameAppointmentScope} from "./model/identity"
export type {AppointmentIdentity} from "./model/identity"
export {getCourseSessionRuleError, hasMandatorySessionsAround} from "./model/course-session-rules"
