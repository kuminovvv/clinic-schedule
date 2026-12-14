import type {Appointment} from "@/entities/appointment"
import type {PatientCourseOption} from "@/features/manage-appointment/ui/appointment-dialog"
import type {PatientCourseIdentity} from "@/features/manage-appointment/ui/appointment-dialog"

export type PatientFilterOption = {
    key: string
    patientNumber: number
    label: string
    kind: "course" | "plan" | "legacy" | "standalone"
    courseKey?: string
    courseId?: string
    planId?: string
    planDate?: string
}

export type SelectedPatientContext = {
    patientNumber?: number
    courseKey?: string
    courseIdentity?: PatientCourseIdentity
    planId?: string
    planDate?: string
    requireExplicitCourseSelection?: boolean
}

type UseCalendarPatientFilterProps = {
    appointments: Appointment[]
    patientCourses: PatientCourseOption[]
    savedPatientNumbers: number[]
    selectedPatientKey: string | null
    selectedPatientOptionSnapshot: PatientFilterOption | null
}

const courseOptionKey = (course: PatientCourseOption) => `${course.planId}:${course.courseId}`
const shortDate = (value: string) => value.split("-").reverse().join(".")

const filterAppointmentsByPatient = (
    items: Appointment[],
    selectedPatientOption: PatientFilterOption | null,
    planDatePlanIds: Map<string, Set<string>>,
) => {
    if (!selectedPatientOption) return items
    return items.filter((appointment) => {
        if (selectedPatientOption.kind === "course") {
            return appointment.sourceCourseId === selectedPatientOption.courseId ||
                (!appointment.sourceCourseId && Boolean(selectedPatientOption.planId) && appointment.sourcePlanId === selectedPatientOption.planId && appointment.patientNumber === selectedPatientOption.patientNumber) ||
                (!appointment.sourceCourseId && !appointment.sourcePlanId && Boolean(selectedPatientOption.planDate) && appointment.sourcePlanDate === selectedPatientOption.planDate && planDatePlanIds.get(selectedPatientOption.planDate!)?.size === 1 && appointment.patientNumber === selectedPatientOption.patientNumber)
        }
        if (selectedPatientOption.kind === "plan") return appointment.sourcePlanId === selectedPatientOption.planId && appointment.patientNumber === selectedPatientOption.patientNumber
        if (selectedPatientOption.kind === "legacy") return !appointment.sourceCourseId && !appointment.sourcePlanId && appointment.sourcePlanDate === selectedPatientOption.planDate && appointment.patientNumber === selectedPatientOption.patientNumber
        return appointment.patientNumber === selectedPatientOption.patientNumber && !appointment.sourceCourseId && !appointment.sourcePlanId && !appointment.sourcePlanDate
    })
}

export const useCalendarPatientFilter = (props: UseCalendarPatientFilterProps) => {
    const {appointments, patientCourses, savedPatientNumbers, selectedPatientKey, selectedPatientOptionSnapshot} = props
    const patientFilterOptionMap = new Map<string, PatientFilterOption>()
    for (const course of patientCourses) {
        const key = `course:${course.courseId}`
        patientFilterOptionMap.set(key, {
            key,
            patientNumber: course.patientNumber,
            label: `Пациент ${course.patientNumber} · курс · ${shortDate(course.arrivalDate)}–${shortDate(course.departureDate)}`,
            kind: "course",
            courseKey: courseOptionKey(course),
            courseId: course.courseId,
            planId: course.planId,
            planDate: course.planDate,
        })
    }
    const planDatePlanIds = new Map<string, Set<string>>()
    for (const course of patientCourses) {
        const planIds = planDatePlanIds.get(course.planDate) ?? new Set<string>()
        planIds.add(course.planId)
        planDatePlanIds.set(course.planDate, planIds)
    }
    for (const appointment of appointments) {
        if (appointment.patientNumber == null) continue
        const number = appointment.patientNumber
        if (appointment.sourceCourseId) {
            if (!patientCourses.some((course) => course.courseId === appointment.sourceCourseId)) {
                const key = `course:${appointment.sourceCourseId}`
                patientFilterOptionMap.set(key, {
                    key, patientNumber: number, label: `Пациент ${number} · курс лечения`,
                    kind: "course", courseKey: appointment.sourcePlanId ? `${appointment.sourcePlanId}:${appointment.sourceCourseId}` : undefined, courseId: appointment.sourceCourseId, planId: appointment.sourcePlanId, planDate: appointment.sourcePlanDate,
                })
            }
        } else if (appointment.sourcePlanId) {
            const hasCourse = patientCourses.some((course) => course.planId === appointment.sourcePlanId && course.patientNumber === number)
            if (!hasCourse) {
                const key = `plan:${appointment.sourcePlanId}:${number}`
                patientFilterOptionMap.set(key, {
                    key, patientNumber: number, label: `Пациент ${number} · план лечения`,
                    kind: "plan", planId: appointment.sourcePlanId, planDate: appointment.sourcePlanDate,
                })
            }
        } else if (appointment.sourcePlanDate) {
            const uniquelyLinked = planDatePlanIds.get(appointment.sourcePlanDate)?.size === 1 && patientCourses.some((course) => course.planDate === appointment.sourcePlanDate && course.patientNumber === number)
            if (!uniquelyLinked) {
                const key = `legacy:${appointment.sourcePlanDate}:${number}`
                patientFilterOptionMap.set(key, {
                    key, patientNumber: number, label: `Пациент ${number} · старые записи ${shortDate(appointment.sourcePlanDate)}`,
                    kind: "legacy", planDate: appointment.sourcePlanDate,
                })
            }
        } else {
            const key = `standalone:${number}`
            patientFilterOptionMap.set(key, {key, patientNumber: number, label: `Пациент ${number} · отдельные записи`, kind: "standalone"})
        }
    }
    if (selectedPatientKey && !patientFilterOptionMap.has(selectedPatientKey)) {
        const [kind, identity, patientValue] = selectedPatientKey.split(":")
        const number = Number(kind === "standalone" ? identity : patientValue)
        if (Number.isInteger(number) && number > 0) {
            if (kind === "standalone") patientFilterOptionMap.set(selectedPatientKey, {key: selectedPatientKey, patientNumber: number, label: `Пациент ${number} · отдельные записи`, kind: "standalone"})
            else if (kind === "legacy") patientFilterOptionMap.set(selectedPatientKey, {key: selectedPatientKey, patientNumber: number, label: `Пациент ${number} · старые записи ${shortDate(identity)}`, kind: "legacy", planDate: identity})
            else if (kind === "plan") patientFilterOptionMap.set(selectedPatientKey, {key: selectedPatientKey, patientNumber: number, label: `Пациент ${number} · план лечения`, kind: "plan", planId: identity})
        }
    }
    if (selectedPatientOptionSnapshot && !patientFilterOptionMap.has(selectedPatientOptionSnapshot.key)) {
        patientFilterOptionMap.set(selectedPatientOptionSnapshot.key, selectedPatientOptionSnapshot)
    }
    const patientFilterOptions = [...patientFilterOptionMap.values()].sort((first, second) => first.patientNumber - second.patientNumber || first.label.localeCompare(second.label, "ru"))
    const selectedPatientOption = patientFilterOptions.find((option) => option.key === selectedPatientKey) ??
        (selectedPatientOptionSnapshot?.key === selectedPatientKey ? selectedPatientOptionSnapshot : null)
    const selectedPatientNumber = selectedPatientOption?.patientNumber ?? null
    const selectedCourseKey = selectedPatientOption?.courseKey
    const patientNumbers = [...new Set([
        ...appointments.flatMap((appointment) => appointment.patientNumber != null ? [appointment.patientNumber] : []),
        ...(selectedPatientNumber !== null ? [selectedPatientNumber] : []),
    ])].sort((first, second) => first - second)
    const assignablePatientNumbers = [...new Set([...savedPatientNumbers, ...patientNumbers])]
        .sort((first, second) => first - second)
    const visibleAppointments = filterAppointmentsByPatient(appointments, selectedPatientOption, planDatePlanIds)
    const selectedPatientContext: SelectedPatientContext = {
        patientNumber: selectedPatientNumber ?? undefined,
        courseKey: selectedCourseKey,
        courseIdentity: selectedPatientOption?.courseId ? {courseId: selectedPatientOption.courseId, planId: selectedPatientOption.planId, planDate: selectedPatientOption.planDate} : undefined,
        planId: selectedPatientOption?.planId,
        planDate: selectedPatientOption?.planDate,
        requireExplicitCourseSelection: selectedPatientOption?.kind === "legacy" || selectedPatientOption?.kind === "standalone",
    }

    return {
        patientFilterOptions,
        selectedPatientOption,
        assignablePatientNumbers,
        visibleAppointments,
        selectedPatientContext,
        filterAppointmentsByPatient: (items: Appointment[], option: PatientFilterOption | null) => filterAppointmentsByPatient(items, option, planDatePlanIds),
    }
}
