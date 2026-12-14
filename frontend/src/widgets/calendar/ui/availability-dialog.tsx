import {useEffect, useState} from "react"
import type {Appointment} from "@/entities/appointment"
import type {CalendarSettings} from "@/entities/calendar-settings"
import type {Procedure} from "@/entities/procedure"
import type {PatientCourseIdentity, PatientCourseOption} from "@/features/manage-appointment/ui/appointment-dialog"
import {addDays, formatDateKey, formatDateTimeLocal} from "@/shared/lib/calendar-date"
import {requestBackend} from "@/shared/api/backend-client"
import {Button} from "@/shared/ui/shadcn/button"
import {Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle} from "@/shared/ui/shadcn/dialog"
import {roomKey} from "./availability"
import {useAvailabilityPatient, type AvailabilityPatientContext} from "./use-availability-patient"
import {AvailabilityDialogFields} from "./availability-dialog-fields"
import {dayFormatter, durationOptions, intervalLabel, roomLabel, roomValue} from "./availability-dialog-helpers"
import {findAvailabilityCandidates, type RoomSlot} from "./availability-dialog-search"

type AvailabilityDialogProps = {
  open: boolean
  startDate: Date
  now: Date
  settings: CalendarSettings
  rooms: string[]
  procedures: Procedure[]
  proceduresLoading: boolean
  proceduresError: boolean
  patientCourses: PatientCourseOption[]
  patientCoursesLoading: boolean
  patientCoursesError: boolean
  onRetryPatientCourses: () => void
  initialRoom?: string
  initialDuration?: number
  initialPatientNumber?: number
  initialCourseKey?: string
  initialCourseIdentity?: PatientCourseIdentity
  initialPlanId?: string
  initialPlanDate?: string
  requireExplicitCourseSelection?: boolean
  source?: Appointment
  onClose: () => void
  onSelectSlot: (startAt: string, endAt: string, room: string, patientNumber?: number, procedureId?: string, patientContext?: AvailabilityPatientContext) => void
  onShowSlot: (startAt: string, endAt: string, room: string, patientNumber?: number, procedureId?: string, patientContext?: AvailabilityPatientContext) => void
}

export const AvailabilityDialog = (props: AvailabilityDialogProps) => {
  const {
    open,
    startDate,
    now,
    settings,
    rooms,
    procedures,
    proceduresLoading,
    proceduresError,
    patientCourses,
    patientCoursesLoading,
    patientCoursesError,
    onRetryPatientCourses,
    initialRoom,
    initialDuration,
    initialPatientNumber,
    initialCourseKey,
    initialCourseIdentity,
    initialPlanId,
    initialPlanDate,
    requireExplicitCourseSelection,
    source,
    onClose,
    onSelectSlot,
    onShowSlot,
  } = props
  const [dateKey, setDateKey] = useState(formatDateKey(startDate < now && formatDateKey(startDate) < formatDateKey(now) ? now : startDate))
  const [notBefore, setNotBefore] = useState(source ? "00:00" : formatDateTimeLocal(startDate).slice(11))
  const [duration, setDuration] = useState(initialDuration ?? 50)
  const [room, setRoom] = useState(initialRoom !== undefined ? roomValue(initialRoom) : "all")
  const [patient, setPatient] = useState(initialPatientNumber == null ? "" : String(initialPatientNumber))
  const [attempt, setAttempt] = useState(0)
  const [shownCount, setShownCount] = useState(24)
  const [selectedKey, setSelectedKey] = useState("")
  const [loaded, setLoaded] = useState<{key: string; appointments: Appointment[]; error: string} | null>(null)
  const [courseLoaded, setCourseLoaded] = useState<{key: string; appointments: Appointment[]; error: string} | null>(null)
  const to = formatDateKey(addDays(new Date(dateKey + "T00:00"), 14))
  const queryKey = dateKey + ":" + attempt

  useEffect(() => {
    if (!open) return
    let active = true
    const key = dateKey + ":" + attempt
    void Promise.resolve().then(async () => {
      if (!active) return
      setLoaded(null)
      try {
        const appointments = await requestBackend<Appointment[]>("/v1/appointments?from=" + dateKey + "&to=" + to, "GET", undefined, {notifyOnError: false})
        if (active) setLoaded({key, appointments: appointments ?? [], error: ""})
      } catch {
        if (active) setLoaded({key, appointments: [], error: "Не удалось загрузить актуальное расписание."})
      }
    })
    return () => {active = false}
  }, [open, dateKey, to, attempt])

  const globalIsLoading = loaded?.key !== queryKey
  const globalError = loaded?.key === queryKey ? loaded.error : ""
  const globalAppointments = loaded?.key === queryKey ? loaded.appointments : []
  const roomNames = [...new Map([...rooms, ...globalAppointments.map(item => item.room ?? ""), source?.room ?? "", initialRoom ?? ""].filter(name => roomKey(name)).map(name => [roomKey(name), name.trim()])).values()].sort((a,b) => a.localeCompare(b,"ru",{numeric:true}))
  const patientNumbers = [...new Set([...patientCourses.map(course => course.patientNumber), ...globalAppointments.flatMap(item => item.patientNumber == null ? [] : [item.patientNumber]), ...(initialPatientNumber == null ? [] : [initialPatientNumber])])].sort((a,b) => a-b)
  const patientNumber = source ? source.patientNumber : patient && patientNumbers.includes(Number(patient)) ? Number(patient) : undefined
  const patientAvailability = useAvailabilityPatient({open,patientNumber,initialPatientNumber,patientCourses,patientCoursesLoading,patientCoursesError,initialCourseKey,initialCourseIdentity,initialPlanId,initialPlanDate,requireExplicitCourseSelection,source})
  const selectedCourse = patientAvailability.selectedCourse
  const selectedCoursePlanId = selectedCourse?.planId
  const selectedCourseId = selectedCourse?.courseId
  const courseQueryKey = selectedCourse ? `${selectedCourse.planId}:${selectedCourse.courseId}` : ""
  useEffect(() => {
    if (!open || !selectedCoursePlanId || !selectedCourseId) return
    let active = true
    const key = `${selectedCoursePlanId}:${selectedCourseId}`
    void requestBackend<Appointment[]>(
      `/v1/appointments?planId=${encodeURIComponent(selectedCoursePlanId)}&courseId=${encodeURIComponent(selectedCourseId)}`,
      "GET", undefined, {notifyOnError: false},
    ).then(result => {
      if (!result) throw new Error("Empty course appointment response")
      if (active) setCourseLoaded({key, appointments: result, error: ""})
    }).catch(() => {
      if (active) setCourseLoaded({key, appointments: [], error: "Не удалось загрузить историю назначений курса."})
    })
    return () => {active = false}
  }, [open, selectedCoursePlanId, selectedCourseId, attempt])
  const courseIsLoading = Boolean(selectedCourse && courseLoaded?.key !== courseQueryKey)
  const courseError = selectedCourse && courseLoaded?.key === courseQueryKey ? courseLoaded.error : ""
  const courseAppointments = selectedCourse && courseLoaded?.key === courseQueryKey ? courseLoaded.appointments : []
  const appointments = [...new Map([...globalAppointments, ...courseAppointments].map(item => [item.id, item])).values()]
  const procedureCatalogLoading = patientNumber != null && proceduresLoading
  const procedureCatalogError = patientNumber != null && proceduresError && procedures.length === 0
  const isLoading = globalIsLoading || courseIsLoading || procedureCatalogLoading
  const error = globalError || courseError || (procedureCatalogError ? "Не удалось загрузить каталог процедур. Обновите страницу и повторите поиск." : "")
  const selectedDuration = source ? Math.round((new Date(source.endAt).getTime()-new Date(source.startAt).getTime())/60000) : duration
  const durationValues = [...new Set([settings.timeStepMinutes, ...durationOptions, duration])].filter(value => value > 0 && value <= 720 && value % settings.timeStepMinutes === 0).sort((a,b) => a-b)
  const actualDuration = source ? selectedDuration : durationValues.includes(duration) ? duration : durationValues.find(value => value >= duration) ?? durationValues.at(-1) ?? 0
  const selectedRooms = source ? [source.room ?? ""] : room === "all" ? roomNames.length ? roomNames : [""] : [roomNames.find(name => roomValue(name) === room) ?? ""]
  const slots = isLoading || error || patientAvailability.isBlocked ? [] : findAvailabilityCandidates({
    appointments, settings, selectedRooms, procedures, patientNumber, selectedCourse, source,
    dateKey, notBefore, now, actualDuration, patientAvailability,
  })
  const keyOf = (slot: RoomSlot) => formatDateTimeLocal(slot.start) + "|" + slot.room
  const chosen = slots.find(slot => keyOf(slot) === selectedKey)
  const reset = () => {setSelectedKey("");setShownCount(24)}
  const commitSlot = (slot: RoomSlot, show: boolean) => {
    const callback = show ? onShowSlot : onSelectSlot
    callback(formatDateTimeLocal(slot.start),formatDateTimeLocal(slot.end),slot.room,patientNumber,slot.procedureId,{...patientAvailability.context,isAdditional:slot.isOutsideCourse})
  }

  return (
    <Dialog open={open} onOpenChange={next => !next && onClose()}>
      <DialogContent data-testid="availability-dialog" className="flex max-h-[calc(100dvh-2rem)] w-[calc(100%-2rem)] flex-col gap-0 overflow-hidden rounded-2xl p-0 sm:max-w-[880px]">
        <DialogHeader className="shrink-0 border-b border-slate-200 px-6 py-5 pr-12">
          <DialogTitle className="text-xl font-semibold tracking-tight text-slate-950">{source ? "Подобрать время переноса" : "Найти свободное время"}</DialogTitle>
          <DialogDescription>{source ? source.title + " · выберите новое время этого сеанса" : "Выберите кабинет, длительность и дату. Найденные интервалы можно показать в календаре."}</DialogDescription>
        </DialogHeader>
        <div className="grid min-h-0 flex-1 overflow-y-auto md:grid-cols-[244px_minmax(0,1fr)] md:overflow-hidden">
          <AvailabilityDialogFields
            dateKey={dateKey} now={now} notBefore={notBefore} actualDuration={actualDuration} durationValues={durationValues}
            selectedDuration={selectedDuration} source={source} room={room} roomNames={roomNames} patientNumber={patientNumber}
            patientNumbers={patientNumbers} selectedCourseKey={patientAvailability.selectedCourseKey}
            courseOptions={patientAvailability.options} patientCoursesLoading={patientCoursesLoading}
            helpText={source?.sourceCourseId ? "Кабинет и длительность сеанса сохраняются. Учитываются курс, ограничения процедуры и отсутствия пациента." : source ? "Выбранное время будет использовано для переноса существующей записи." : patientNumber == null ? "Общая запись блокирует всё расписание. Для параллельной записи выберите пациента." : "Поиск учитывает расписание выбранного курса, ограничения процедур и отсутствия пациента. Окна за пределами периода лечения отмечены как дополнительные и потребуют подтверждения."}
            onDateChange={value => {setDateKey(value);setNotBefore("00:00");reset()}}
            onNotBeforeChange={value => {setNotBefore(value);reset()}}
            onDurationChange={value => {setDuration(value);reset()}}
            onRoomChange={value => {setRoom(value);reset()}}
            onPatientChange={value => {setPatient(value);reset()}}
            onCourseChange={value => {patientAvailability.selectCourse(value);reset()}}
          />
          <section className="flex min-h-0 min-w-0 flex-col md:overflow-hidden" aria-label="Результаты поиска">
            <div className="flex shrink-0 items-center justify-between gap-2 border-b border-slate-100 px-5 py-3">
              <div><h3 className="text-sm font-semibold text-slate-900">Подходящие интервалы</h3><p className="mt-0.5 text-xs text-slate-500">Ближайшие 14 дней · предварительный подбор</p></div>
              <span className="shrink-0 text-xs tabular-nums text-slate-500">{isLoading || error ? "" : slots.length + " вариантов"}</span>
            </div>
            <div className="min-h-0 flex-1 px-4 py-2 md:overflow-y-auto" aria-busy={isLoading}>
              {isLoading ? <p role="status" className="py-12 text-center text-sm text-slate-500">Проверяем расписание…</p> : error ? <div className="py-8 text-center"><p role="alert" className="text-sm text-red-700">{error}</p><Button variant="outline" className="mt-3" onClick={() => {setAttempt(value=>value+1);reset()}}>Повторить поиск</Button></div> : patientAvailability.blockedMessage ? <div className="py-8 text-center"><p role={patientCoursesError || patientAvailability.absenceError ? "alert" : "status"} className="text-sm text-slate-600">{patientAvailability.blockedMessage}</p>{patientCoursesError && <Button variant="outline" className="mt-3" onClick={onRetryPatientCourses}>Повторить загрузку курсов</Button>}{patientAvailability.absenceError && <Button variant="outline" className="mt-3" onClick={() => {patientAvailability.retryAbsences();reset()}}>Повторить проверку отсутствий</Button>}</div> : !slots.length ? <div className="py-12 text-center"><p className="font-medium text-slate-800">Подходящих окон нет</p><p className="mt-2 text-xs text-slate-500">Измените дату, длительность или кабинет.</p></div> : <>
                <div className="grid grid-cols-[minmax(0,1fr)_112px_minmax(0,1fr)] gap-2 px-2 py-2 text-[11px] font-medium uppercase tracking-wide text-slate-400"><span>Дата</span><span>Время</span><span>Кабинет</span></div>
                {slots.slice(0,shownCount).map(slot => <button key={keyOf(slot)} type="button" aria-label={dayFormatter.format(slot.start)+", "+intervalLabel(slot)+", "+roomLabel(slot.room)+(slot.isOutsideCourse ? ", за пределами курса" : "")} aria-pressed={keyOf(slot)===selectedKey} data-testid="availability-candidate" className={"grid w-full grid-cols-[minmax(0,1fr)_112px_minmax(0,1fr)] items-center gap-2 rounded-lg border px-2 py-2.5 text-left text-xs transition focus-visible:outline-2 focus-visible:outline-blue-500 "+(keyOf(slot)===selectedKey ? "border-blue-300 bg-blue-50 text-blue-900" : "border-transparent text-slate-700 hover:bg-slate-50")} onClick={()=>setSelectedKey(keyOf(slot))}>
                  <span className="capitalize">{dayFormatter.format(slot.start)}{slot.isOutsideCourse && <span className="ml-1 text-[10px] text-amber-700">вне курса</span>}</span><span className="font-semibold tabular-nums">{intervalLabel(slot)}</span><span className="break-words">{roomLabel(slot.room)}</span>
                </button>)}
                {shownCount<slots.length && <Button variant="ghost" className="my-2 w-full text-blue-700" onClick={()=>setShownCount(count=>count+24)}>Показать ещё</Button>}
              </>}
            </div>
          </section>
        </div>
        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-slate-200 bg-white px-5 py-3">
          <div className="min-w-0 flex-1 text-xs text-slate-600">{chosen ? dayFormatter.format(chosen.start)+ " · "+intervalLabel(chosen)+" · "+roomLabel(chosen.room) : "Выберите интервал из списка"}</div>
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="ghost" onClick={onClose}>Закрыть</Button>
            <Button type="button" variant="outline" disabled={!chosen} data-testid="availability-show" onClick={()=>chosen&&commitSlot(chosen,true)}>Показать в календаре</Button>
            <Button type="button" disabled={!chosen} data-testid="availability-slot" className="bg-blue-600 text-white hover:bg-blue-700" onClick={()=>chosen&&commitSlot(chosen,false)}>{source ? "Выбрать перенос" : "Выбрать время"}</Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
