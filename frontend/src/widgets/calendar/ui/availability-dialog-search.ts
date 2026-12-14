import {getCourseSessionRuleError, type Appointment} from "@/entities/appointment"
import type {CalendarSettings} from "@/entities/calendar-settings"
import type {Procedure} from "@/entities/procedure"
import type {PatientCourseOption} from "@/features/manage-appointment/ui/appointment-dialog"
import {addDays, formatDateKey, formatDateTimeLocal} from "@/shared/lib/calendar-date"
import {findAvailableSlots, roomKey, type AvailableSlot} from "./availability"

export type RoomSlot = AvailableSlot & {room: string; procedureId?: string; isOutsideCourse: boolean}

type PatientAvailabilityRules = {
    isDateAllowed: (date: string, allowOutsideCourse?: boolean) => boolean
    isOutsideCourse: (date: string) => boolean
}

type FindAvailabilityCandidatesProps = {
    appointments: Appointment[]
    settings: CalendarSettings
    selectedRooms: string[]
    procedures: Procedure[]
    patientNumber?: number
    selectedCourse?: PatientCourseOption
    source?: Appointment
    dateKey: string
    notBefore: string
    now: Date
    actualDuration: number
    patientAvailability: PatientAvailabilityRules
}

const procedureDuration = (procedure: Procedure) => procedure.durationMinutes + procedure.preparationMinutes

export const findAvailabilityCandidates = (props: FindAvailabilityCandidatesProps): RoomSlot[] => {
    const {
        appointments, settings, selectedRooms, procedures, patientNumber, selectedCourse, source,
        dateKey, notBefore, now, actualDuration, patientAvailability,
    } = props
    if (!actualDuration || !/^\d{2}:\d{2}$/.test(notBefore)) return []
    const from = new Date(dateKey + "T" + notBefore)
    if (!Number.isFinite(from.getTime())) return []
    const courseScope = selectedCourse ? {
        patientNumber: selectedCourse.patientNumber,
        sourceCourseId: selectedCourse.courseId,
        sourcePlanId: selectedCourse.planId,
        sourcePlanDate: selectedCourse.planDate,
        severity: selectedCourse.severity,
        stayDays: selectedCourse.stayDays,
        procedureIds: selectedCourse.procedureIds,
        procedureCounts: selectedCourse.procedureCounts,
        procedurePrerequisites: selectedCourse.procedurePrerequisites,
        procedurePrerequisiteOverrides: selectedCourse.procedurePrerequisiteOverrides,
        procedurePrerequisiteAlternatives: selectedCourse.procedurePrerequisiteAlternatives,
    } : undefined
    const result: RoomSlot[] = []

    for (const name of selectedRooms) {
        const shouldResolveProcedure = patientNumber != null && Boolean(selectedCourse || source?.procedureId)
        const assignedProcedures = !shouldResolveProcedure ? [] : source?.procedureId
            ? procedures.filter(procedure => procedure.id === source.procedureId)
            : procedures.filter(procedure => roomKey(procedure.room) === roomKey(name))
        const roomProcedures = assignedProcedures.length || !shouldResolveProcedure || source?.procedureId
            ? assignedProcedures
            : procedures.filter(procedure => !roomKey(procedure.room) && procedureDuration(procedure) === actualDuration)
        if (shouldResolveProcedure && roomProcedures.length === 0) continue
        const procedureCandidates = !shouldResolveProcedure ? [] : source?.procedureId || roomProcedures.length === 1
            ? roomProcedures
            : roomProcedures.filter(procedure => procedureDuration(procedure) === actualDuration)
        if (shouldResolveProcedure && procedureCandidates.length === 0) continue
        const slotDuration = !source && procedureCandidates.length === 1 && roomProcedures.length === 1
            ? procedureDuration(procedureCandidates[0])
            : actualDuration
        const target = {
            id: source?.id,
            patientNumber,
            sourcePlanDate: source?.sourcePlanDate ?? selectedCourse?.planDate,
            sourcePlanId: source?.sourcePlanId ?? selectedCourse?.planId,
            sourceCourseId: source?.sourceCourseId ?? selectedCourse?.courseId,
            room: name,
        }

        for (let offset = 0; offset < 14; offset += 1) {
            const day = offset === 0 ? from : new Date(formatDateKey(addDays(from, offset)) + "T00:00")
            const date = formatDateKey(day)
            const outsideCourse = patientAvailability.isOutsideCourse(date)
            if (!patientAvailability.isDateAllowed(date, !source || Boolean(source.isAdditional))) continue
            if (source?.isAdditional && !outsideCourse) continue
            const candidates = findAvailableSlots({
                appointments,
                workWeek: settings.workWeek,
                fromDate: day,
                durationMinutes: slotDuration,
                timeStepMinutes: settings.timeStepMinutes,
                now,
                horizonDays: 1,
                limit: 300,
                target,
            })
            const byInterval = new Map<string, {slot: AvailableSlot; procedureIds: string[]}>()
            for (const candidate of candidates) {
                const startAt = formatDateTimeLocal(candidate.start)
                const endAt = formatDateTimeLocal(candidate.end)
                if (source && startAt === source.startAt.slice(0, 16) && endAt === source.endAt.slice(0, 16)) continue
                const validProcedures = procedureCandidates.filter(procedure => !selectedCourse || !getCourseSessionRuleError({
                    appointments,
                    scope: courseScope!,
                    procedure,
                    procedures,
                    startAt,
                    endAt,
                    isAdditional: outsideCourse,
                    excludeAppointmentId: source?.id,
                }))
                if (shouldResolveProcedure && validProcedures.length === 0) continue
                const key = `${startAt}|${endAt}`
                const existing = byInterval.get(key)
                if (existing) existing.procedureIds.push(...validProcedures.map(procedure => procedure.id))
                else byInterval.set(key, {slot: candidate, procedureIds: validProcedures.map(procedure => procedure.id)})
            }
            const distinct: {slot: AvailableSlot; procedureIds: string[]}[] = []
            for (const candidate of byInterval.values()) {
                if (!distinct.length || candidate.slot.start >= distinct[distinct.length - 1].slot.end) distinct.push(candidate)
            }
            const samples = distinct.length > 4
                ? [distinct[0], distinct[1], distinct[Math.floor(distinct.length / 2)], distinct[distinct.length - 1]]
                : distinct
            result.push(...samples.map(item => ({
                ...item.slot,
                room: name,
                procedureId: item.procedureIds.length === 1 ? item.procedureIds[0] : undefined,
                isOutsideCourse: outsideCourse,
            })))
        }
    }
    return result.sort((first, second) => first.start.getTime() - second.start.getTime() || first.room.localeCompare(second.room, "ru"))
}
