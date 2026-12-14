import type {Appointment} from "@/entities/appointment"
import type {PatientCourseOption} from "@/features/manage-appointment/ui/appointment-dialog"
import {formatDateKey} from "@/shared/lib/calendar-date"
import {DatePicker} from "@/shared/ui/shadcn/date-picker"
import {controlClass, roomLabel, roomValue} from "./availability-dialog-helpers"

type AvailabilityDialogFieldsProps = {
    dateKey: string
    now: Date
    notBefore: string
    actualDuration: number
    durationValues: number[]
    selectedDuration: number
    source?: Appointment
    room: string
    roomNames: string[]
    patientNumber?: number
    patientNumbers: number[]
    selectedCourseKey: string
    courseOptions: PatientCourseOption[]
    patientCoursesLoading: boolean
    helpText: string
    onDateChange: (value: string) => void
    onNotBeforeChange: (value: string) => void
    onDurationChange: (value: number) => void
    onRoomChange: (value: string) => void
    onPatientChange: (value: string) => void
    onCourseChange: (value: string) => void
}

export const AvailabilityDialogFields = (props: AvailabilityDialogFieldsProps) => {
    const {
        dateKey, now, notBefore, actualDuration, durationValues, selectedDuration, source, room, roomNames,
        patientNumber, patientNumbers, selectedCourseKey, courseOptions, patientCoursesLoading, helpText,
        onDateChange, onNotBeforeChange, onDurationChange, onRoomChange, onPatientChange, onCourseChange,
    } = props
    return <section aria-label="Параметры поиска" className="space-y-4 border-b border-slate-200 bg-slate-50/60 p-4 md:overflow-y-auto md:border-r md:border-b-0 md:p-5">
        <div className="min-w-0 space-y-1.5">
            <label className="block text-xs font-medium text-slate-600">Начать поиск с</label>
            <DatePicker ariaLabel="Дата начала поиска" className="h-10 w-full min-w-0 border-slate-200 bg-white text-sm" dateKey={dateKey} minDateKey={formatDateKey(now)} onChange={onDateChange}/>
        </div>
        <div className="space-y-1.5">
            <label htmlFor="availability-not-before" className="block text-xs font-medium text-slate-600">Не раньше (в первый день)</label>
            <input id="availability-not-before" type="time" className={controlClass} value={notBefore} onChange={event => onNotBeforeChange(event.target.value)}/>
        </div>
        <div className="space-y-1.5">
            <label htmlFor="availability-duration" className="block text-xs font-medium text-slate-600">Длительность</label>
            <select id="availability-duration" aria-label="Длительность свободного окна" className={controlClass} disabled={Boolean(source)} value={actualDuration} onChange={event => onDurationChange(Number(event.target.value))}>
                {(source ? [selectedDuration] : durationValues).map(value => <option key={value} value={value}>{value} мин.</option>)}
            </select>
        </div>
        <div className="space-y-1.5">
            <label htmlFor="availability-room" className="block text-xs font-medium text-slate-600">Кабинет</label>
            {source ? <div className="break-words rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-slate-700">{roomLabel(source.room ?? "")}</div> :
                <select id="availability-room" aria-label="Кабинет поиска" className={controlClass} value={room} onChange={event => onRoomChange(event.target.value)}>
                    <option value="all">Все кабинеты</option><option value="room:">Без кабинета</option>
                    {roomNames.map(name => <option key={roomValue(name)} value={roomValue(name)}>{name}</option>)}
                </select>}
        </div>
        <div className="space-y-1.5">
            <label htmlFor="availability-patient" className="block text-xs font-medium text-slate-600">Пациент</label>
            {source ? <div className="rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm">{source.patientNumber == null ? "Общая запись" : "Пациент "+source.patientNumber}</div> :
                <select id="availability-patient" aria-label="Пациент поиска" className={controlClass} value={patientNumber == null ? "" : String(patientNumber)} onChange={event => onPatientChange(event.target.value)}>
                    <option value="">Общая запись</option>{patientNumbers.map(number => <option key={number} value={number}>Пациент {number}</option>)}
                </select>}
        </div>
        {!source && patientNumber != null && courseOptions.length > 0 && <div className="space-y-1.5">
            <label htmlFor="availability-course" className="block text-xs font-medium text-slate-600">Курс лечения</label>
            <select id="availability-course" aria-label="Курс пациента для поиска" className={controlClass} value={selectedCourseKey} onChange={event => onCourseChange(event.target.value)}>
                <option value="">Выберите курс</option>
                {courseOptions.map(course => <option key={course.courseId} value={`${course.planId}:${course.courseId}`}>{course.planName} · {course.arrivalDate.split("-").reverse().join(".")}–{course.departureDate.split("-").reverse().join(".")}</option>)}
            </select>
        </div>}
        <p className="text-xs leading-relaxed text-slate-500">{helpText}</p>
        {patientCoursesLoading && <p className="text-xs text-slate-500" role="status">Загружаем курсы пациентов…</p>}
    </section>
}
