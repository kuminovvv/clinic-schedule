import type {Appointment} from "./types"
import {sameAppointmentScope, type AppointmentIdentity} from "./identity"
import type {Procedure} from "@/entities/procedure"

export type CourseAppointmentScope = AppointmentIdentity & {
    patientNumber?: number
    severity?: string
    stayDays?: number
    procedureIds?: string[]
    procedureCounts?: Record<string, number>
    procedurePrerequisites?: Record<string, string>
    procedurePrerequisiteOverrides?: Record<string, string | null>
    procedurePrerequisiteAlternatives?: Record<string, string[]>
}

/** Optional course sessions must fit between two mandatory sessions for the same patient and course on the same day. */
export const hasMandatorySessionsAround = (
    appointments: Appointment[],
    scope: CourseAppointmentScope,
    startAt: string,
    endAt: string,
): boolean => {
    if (scope.patientNumber == null || startAt.length < 16 || endAt.length < 16) return false
    const day = startAt.slice(0, 10)
    const mandatory = appointments.filter(item =>
        item.status !== "cancelled" && !item.optional && item.patientNumber === scope.patientNumber &&
        item.startAt.slice(0, 10) === day && sameAppointmentScope(scope, item),
    )
    return mandatory.some(item => item.endAt.slice(0, 16) <= startAt.slice(0, 16)) &&
        mandatory.some(item => item.startAt.slice(0, 16) >= endAt.slice(0, 16))
}

const calendarDayNumber = (dateTime: string) => {
    const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(dateTime)
    if (!match) return Number.NaN
    return Math.floor(Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])) / 86_400_000)
}

const hasOwn = (value: object | undefined, key: string) => Boolean(value && Object.prototype.hasOwnProperty.call(value, key))

/** Mirrors the server's post-edit course-session admission rules for one candidate. */
export const getCourseSessionRuleError = ({
    appointments,
    scope,
    procedure,
    procedures,
    startAt,
    endAt,
    isAdditional = false,
    excludeAppointmentId,
}: {
    appointments: Appointment[]
    scope: CourseAppointmentScope
    procedure: Procedure
    procedures: Procedure[]
    startAt: string
    endAt: string
    isAdditional?: boolean
    excludeAppointmentId?: string
}): string | null => {
    if (scope.patientNumber == null || !scope.sourceCourseId || !startAt || !endAt) return "Выберите конкретный курс пациента."
    if (isAdditional && scope.procedureIds && !scope.procedureIds.includes(procedure.id)) {
        return "Дополнительный сеанс за пределами лечения возможен только для процедуры, уже включённой в курс."
    }
    if (!isAdditional && !excludeAppointmentId && scope.stayDays && (scope.procedureCounts?.[procedure.id] ?? 0) >= scope.stayDays) {
        return "Для этой процедуры уже назначено максимально допустимое количество сеансов курса."
    }

    const courseAppointments = appointments.filter(item =>
        item.id !== excludeAppointmentId && item.status !== "cancelled" &&
        item.patientNumber === scope.patientNumber && sameAppointmentScope(scope, item),
    )
    const candidateDay = calendarDayNumber(startAt)
    if (!Number.isFinite(candidateDay)) return "Укажите корректную дату сеанса."
    const sameProcedureDays = courseAppointments
        .filter(item => item.procedureId === procedure.id)
        .map(item => calendarDayNumber(item.startAt))
        .filter(Number.isFinite)
    const minIntervalDays = Math.max(0, Math.trunc(procedure.minIntervalDays || 0))
    if (sameProcedureDays.some(day => Math.abs(candidateDay - day) < minIntervalDays)) {
        const fullDays = Math.max(0, minIntervalDays - 1)
        return fullDays === 0
            ? `Процедура «${procedure.name}» уже назначена пациенту на эту дату. Второй сеанс в тот же день запрещён.`
            : `Между сеансами процедуры «${procedure.name}» должно пройти минимум ${fullDays} полных дней.`
    }
    const weeklyLimit = procedure.defaultWeeklyCount > 0 ? procedure.defaultWeeklyCount : 7
    for (let windowStart = candidateDay - 6; windowStart <= candidateDay; windowStart += 1) {
        const count = 1 + sameProcedureDays.filter(day => day >= windowStart && day < windowStart + 7).length
        if (count > weeklyLimit) {
            return `Для процедуры «${procedure.name}» допускается не более ${weeklyLimit} сеансов за любые 7 дней.`
        }
    }

    if (procedure.isOptional && !hasMandatorySessionsAround(courseAppointments, scope, startAt, endAt)) {
        return "Дополнительная процедура должна находиться между двумя основными сеансами пациента в этот день. Выберите другой интервал."
    }

    if (scope.severity !== "high") return null

    const procedureById = new Map(procedures.map(item => [item.id, item]))
    const courseProcedureIds = new Set([...(scope.procedureIds ?? []), procedure.id])
    const prerequisiteIdsFor = (targetID: string): string[] => {
        const alternatives = scope.procedurePrerequisiteAlternatives?.[targetID] ?? []
        if (alternatives.length) return alternatives
        const prerequisite = scope.procedurePrerequisites?.[targetID]
        if (prerequisite) return [prerequisite]
        if (hasOwn(scope.procedurePrerequisiteOverrides, targetID)) {
            const override = scope.procedurePrerequisiteOverrides?.[targetID]
            return override ? [override] : []
        }
        return targetID === procedure.id && !scope.procedureIds?.includes(targetID) && !procedure.isRelaxing && !procedure.isOptional && procedure.defaultPrerequisiteId
            ? [procedure.defaultPrerequisiteId]
            : []
    }
    const ruleProcedureIds = new Set(courseProcedureIds)
    for (const targetID of courseProcedureIds) {
        for (const prerequisiteID of prerequisiteIdsFor(targetID)) ruleProcedureIds.add(prerequisiteID)
    }
    const sessions = courseAppointments.filter(item => item.procedureId && ruleProcedureIds.has(item.procedureId)).map(item => ({
        id: item.id, procedureId: item.procedureId as string, startAt: item.startAt, endAt: item.endAt, optional: Boolean(item.optional),
    }))
    sessions.push({id: excludeAppointmentId ?? "__candidate__", procedureId: procedure.id, startAt, endAt, optional: Boolean(procedure.isOptional)})

    for (const relaxing of sessions) {
        if (!procedureById.get(relaxing.procedureId)?.isRelaxing) continue
        for (const other of sessions) {
            if (other.id === relaxing.id || other.startAt.slice(0, 10) !== relaxing.startAt.slice(0, 10)) continue
            const otherProcedure = procedureById.get(other.procedureId)
            if (otherProcedure && !otherProcedure.isRelaxing && other.startAt.slice(0, 16) < relaxing.endAt.slice(0, 16)) {
                return `Расслабляющая процедура «${procedureById.get(relaxing.procedureId)?.name ?? relaxing.procedureId}» должна предшествовать «${otherProcedure.name}» в этот день.`
            }
        }
    }

    const targets = sessions.filter(session => !session.optional && prerequisiteIdsFor(session.procedureId).length > 0)
    const owner = new Map<string, number>()
    const augment = (targetIndex: number, seen: Set<string>): boolean => {
        const target = targets[targetIndex]
        for (const prerequisiteID of prerequisiteIdsFor(target.procedureId)) {
            for (const preparation of sessions) {
                if (preparation.id === target.id || preparation.optional || preparation.procedureId !== prerequisiteID ||
                    preparation.startAt.slice(0, 10) !== target.startAt.slice(0, 10) || preparation.endAt.slice(0, 16) > target.startAt.slice(0, 16) || seen.has(preparation.id)) continue
                seen.add(preparation.id)
                const previousOwner = owner.get(preparation.id)
                if (previousOwner === undefined || augment(previousOwner, seen)) {
                    owner.set(preparation.id, targetIndex)
                    return true
                }
            }
        }
        return false
    }
    for (let index = 0; index < targets.length; index += 1) {
        if (!augment(index, new Set())) {
            const target = targets[index]
            const names = prerequisiteIdsFor(target.procedureId).map(id => procedureById.get(id)?.name ?? id)
            return `Для процедуры «${procedureById.get(target.procedureId)?.name ?? target.procedureId}» необходим отдельный более ранний сеанс подготовки: ${names.join(" или ")}.`
        }
    }
    return null
}
