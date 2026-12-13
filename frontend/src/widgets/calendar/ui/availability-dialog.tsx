import {useEffect, useState} from "react"
import type {Appointment} from "@/entities/appointment"
import type {CalendarSettings} from "@/entities/calendar-settings"
import {addDays, formatDateKey, formatDateTimeLocal} from "@/shared/lib/calendar-date"
import {requestBackend} from "@/shared/api/backend-client"
import {Button} from "@/shared/ui/shadcn/button"
import {DatePicker} from "@/shared/ui/shadcn/date-picker"
import {Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle} from "@/shared/ui/shadcn/dialog"
import {findAvailableSlots, roomKey, type AvailableSlot} from "./availability"

type AvailabilityDialogProps = {
  open: boolean
  startDate: Date
  now: Date
  settings: CalendarSettings
  rooms: string[]
  initialRoom?: string
  initialDuration?: number
  initialPatientNumber?: number
  initialPlanId?: string
  initialPlanDate?: string
  courseIdentity?: {planId?: string; courseId: string; planDate?: string}
  source?: Appointment
  onClose: () => void
  onSelectSlot: (startAt: string, endAt: string, room: string, patientNumber?: number) => void
  onShowSlot: (startAt: string, endAt: string, room: string, patientNumber?: number) => void
}

type RoomSlot = AvailableSlot & {room: string}
const durationOptions = [15, 20, 30, 40, 45, 50, 60, 75, 90, 120]
const dayFormatter = new Intl.DateTimeFormat("ru-RU", {weekday: "short", day: "numeric", month: "short"})
const controlClass = "h-10 w-full min-w-0 rounded-lg border border-slate-200 bg-white px-3 text-sm text-slate-800 outline-none focus:border-blue-400 focus:ring-2 focus:ring-blue-100"
const roomValue = (room: string) => "room:" + roomKey(room)
const roomLabel = (room: string) => room || "Без кабинета"
const intervalLabel = (slot: AvailableSlot) => formatDateTimeLocal(slot.start).slice(11) + "–" + formatDateTimeLocal(slot.end).slice(11)

export const AvailabilityDialog = (props: AvailabilityDialogProps) => {
  const {
    open,
    startDate,
    now,
    settings,
    rooms,
    initialRoom,
    initialDuration,
    initialPatientNumber,
    initialPlanId,
    initialPlanDate,
    courseIdentity,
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

  const isLoading = loaded?.key !== queryKey
  const error = loaded?.key === queryKey ? loaded.error : ""
  const appointments = loaded?.key === queryKey ? loaded.appointments : []
  const roomNames = [...new Map([...rooms, ...appointments.map(item => item.room ?? ""), source?.room ?? "", initialRoom ?? ""].filter(name => roomKey(name)).map(name => [roomKey(name), name.trim()])).values()].sort((a,b) => a.localeCompare(b,"ru",{numeric:true}))
  const patientNumbers = [...new Set([...appointments.flatMap(item => item.patientNumber == null ? [] : [item.patientNumber]), ...(initialPatientNumber == null ? [] : [initialPatientNumber])])].sort((a,b) => a-b)
  const patientNumber = source ? source.patientNumber : patient && patientNumbers.includes(Number(patient)) ? Number(patient) : undefined
  const selectedCourseIdentity = !source && patientNumber != null && patientNumber === initialPatientNumber ? courseIdentity : undefined
  const selectedPlanId = !source && patientNumber === initialPatientNumber ? initialPlanId : undefined
  const selectedPlanDate = !source && patientNumber === initialPatientNumber ? initialPlanDate : undefined
  const selectedDuration = source ? Math.round((new Date(source.endAt).getTime()-new Date(source.startAt).getTime())/60000) : duration
  const durationValues = [...new Set([settings.timeStepMinutes, ...durationOptions, duration])].filter(value => value > 0 && value <= 720 && value % settings.timeStepMinutes === 0).sort((a,b) => a-b)
  const actualDuration = source ? selectedDuration : durationValues.includes(duration) ? duration : durationValues.find(value => value >= duration) ?? durationValues.at(-1) ?? 0
  const selectedRooms = source ? [source.room ?? ""] : room === "all" ? roomNames.length ? roomNames : [""] : [roomNames.find(name => roomValue(name) === room) ?? ""]
  const slots = (() => {
    if (isLoading || error || !actualDuration || !/^\d{2}:\d{2}$/.test(notBefore)) return []
    const result: RoomSlot[] = []
    const from = new Date(dateKey + "T" + notBefore)
    if (!Number.isFinite(from.getTime())) return []
    for (const name of selectedRooms) {
      // Give each day a few distinct candidates, rather than filling the entire
      // list with many overlapping starts in the first available hour.
      for (let offset=0;offset<14;offset++) {
        const day = offset === 0 ? from : new Date(formatDateKey(addDays(from,offset))+"T00:00")
        const candidates = findAvailableSlots({appointments,workWeek:settings.workWeek,fromDate:day,durationMinutes:actualDuration,timeStepMinutes:settings.timeStepMinutes,now,horizonDays:1,limit:300,target:{id:source?.id,patientNumber,sourcePlanDate:source?.sourcePlanDate ?? selectedCourseIdentity?.planDate ?? selectedPlanDate,sourcePlanId:source?.sourcePlanId ?? selectedCourseIdentity?.planId ?? selectedPlanId,sourceCourseId:source?.sourceCourseId ?? selectedCourseIdentity?.courseId,room:name}})
        const distinct: AvailableSlot[] = []
        for (const candidate of candidates) {
          if (source && formatDateTimeLocal(candidate.start) === source.startAt.slice(0,16) && formatDateTimeLocal(candidate.end) === source.endAt.slice(0,16)) continue
          if (!distinct.length || candidate.start >= distinct[distinct.length-1].end) distinct.push(candidate)
        }
        // Keep early, middle and late choices visible for each day.
        const samples = distinct.length > 4 ? [distinct[0],distinct[1],distinct[Math.floor(distinct.length/2)],distinct[distinct.length-1]] : distinct
        result.push(...samples.map(slot => ({...slot,room:name})))
      }
    }
    return result.sort((a,b) => a.start.getTime()-b.start.getTime() || a.room.localeCompare(b.room,"ru"))
  })()
  const keyOf = (slot: RoomSlot) => formatDateTimeLocal(slot.start) + "|" + slot.room
  const chosen = slots.find(slot => keyOf(slot) === selectedKey)
  const reset = () => {setSelectedKey("");setShownCount(24)}
  const commitSlot = (slot: RoomSlot, show: boolean) => {
    const callback = show ? onShowSlot : onSelectSlot
    callback(formatDateTimeLocal(slot.start),formatDateTimeLocal(slot.end),slot.room,patientNumber)
  }

  return (
    <Dialog open={open} onOpenChange={next => !next && onClose()}>
      <DialogContent data-testid="availability-dialog" className="flex max-h-[calc(100dvh-2rem)] w-[calc(100%-2rem)] flex-col gap-0 overflow-hidden rounded-2xl p-0 sm:max-w-[880px]">
        <DialogHeader className="shrink-0 border-b border-slate-200 px-6 py-5 pr-12">
          <DialogTitle className="text-xl font-semibold tracking-tight text-slate-950">{source ? "Подобрать время переноса" : "Найти свободное время"}</DialogTitle>
          <DialogDescription>{source ? source.title + " · выберите новое время этого сеанса" : "Выберите кабинет, длительность и дату. Найденные интервалы можно показать в календаре."}</DialogDescription>
        </DialogHeader>
        <div className="grid min-h-0 flex-1 overflow-y-auto md:grid-cols-[244px_minmax(0,1fr)] md:overflow-hidden">
          <section aria-label="Параметры поиска" className="space-y-4 border-b border-slate-200 bg-slate-50/60 p-4 md:overflow-y-auto md:border-r md:border-b-0 md:p-5">
            <div className="min-w-0 space-y-1.5">
              <label className="block text-xs font-medium text-slate-600">Начать поиск с</label>
              <DatePicker ariaLabel="Дата начала поиска" className="h-10 w-full min-w-0 border-slate-200 bg-white text-sm" dateKey={dateKey} minDateKey={formatDateKey(now)} onChange={value => {setDateKey(value);setNotBefore("00:00");reset()}}/>
            </div>
            <div className="space-y-1.5">
              <label htmlFor="availability-not-before" className="block text-xs font-medium text-slate-600">Не раньше (в первый день)</label>
              <input id="availability-not-before" type="time" className={controlClass} value={notBefore} onChange={event => {setNotBefore(event.target.value);reset()}}/>
            </div>
            <div className="space-y-1.5">
              <label htmlFor="availability-duration" className="block text-xs font-medium text-slate-600">Длительность</label>
              <select id="availability-duration" aria-label="Длительность свободного окна" className={controlClass} disabled={Boolean(source)} value={actualDuration} onChange={event => {setDuration(Number(event.target.value));reset()}}>
                {(source ? [selectedDuration] : durationValues).map(value => <option key={value} value={value}>{value} мин.</option>)}
              </select>
            </div>
            <div className="space-y-1.5">
              <label htmlFor="availability-room" className="block text-xs font-medium text-slate-600">Кабинет</label>
              {source ? <div className="break-words rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-slate-700">{roomLabel(source.room ?? "")}</div> :
                <select id="availability-room" aria-label="Кабинет поиска" className={controlClass} value={room} onChange={event => {setRoom(event.target.value);reset()}}>
                  <option value="all">Все кабинеты</option><option value="room:">Без кабинета</option>
                  {roomNames.map(name => <option key={roomValue(name)} value={roomValue(name)}>{name}</option>)}
                </select>}
            </div>
            <div className="space-y-1.5">
              <label htmlFor="availability-patient" className="block text-xs font-medium text-slate-600">Пациент</label>
              {source ? <div className="rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm">{source.patientNumber == null ? "Общая запись" : "Пациент "+source.patientNumber}</div> :
                <select id="availability-patient" aria-label="Пациент поиска" className={controlClass} value={patientNumber == null ? "" : String(patientNumber)} onChange={event => {setPatient(event.target.value);reset()}}>
                  <option value="">Общая запись</option>{patientNumbers.map(number => <option key={number} value={number}>Пациент {number}</option>)}
                </select>}
            </div>
          <p className="text-xs leading-relaxed text-slate-500">{source?.sourceCourseId ? "Кабинет и длительность сеанса сохраняются. Ограничения выбранного курса проверяются сервером при подтверждении." : source ? "Выбранное время будет использовано для переноса существующей записи." : patientNumber == null ? "Общая запись блокирует всё расписание. Для параллельной записи выберите пациента." : "При выборе окна откроется добавление сеанса в курс пациента. Если курс нельзя определить однозначно, его можно будет выбрать в форме."}</p>
          </section>
          <section className="flex min-h-0 min-w-0 flex-col md:overflow-hidden" aria-label="Результаты поиска">
            <div className="flex shrink-0 items-center justify-between gap-2 border-b border-slate-100 px-5 py-3">
              <div><h3 className="text-sm font-semibold text-slate-900">Подходящие интервалы</h3><p className="mt-0.5 text-xs text-slate-500">Ближайшие 14 дней · предварительный подбор</p></div>
              <span className="shrink-0 text-xs tabular-nums text-slate-500">{isLoading || error ? "" : slots.length + " вариантов"}</span>
            </div>
            <div className="min-h-0 flex-1 px-4 py-2 md:overflow-y-auto" aria-busy={isLoading}>
              {isLoading ? <p role="status" className="py-12 text-center text-sm text-slate-500">Проверяем расписание…</p> : error ? <div className="py-8 text-center"><p role="alert" className="text-sm text-red-700">{error}</p><Button variant="outline" className="mt-3" onClick={() => {setAttempt(value=>value+1);reset()}}>Повторить поиск</Button></div> : !slots.length ? <div className="py-12 text-center"><p className="font-medium text-slate-800">Подходящих окон нет</p><p className="mt-2 text-xs text-slate-500">Измените дату, длительность или кабинет.</p></div> : <>
                <div className="grid grid-cols-[minmax(0,1fr)_112px_minmax(0,1fr)] gap-2 px-2 py-2 text-[11px] font-medium uppercase tracking-wide text-slate-400"><span>Дата</span><span>Время</span><span>Кабинет</span></div>
                {slots.slice(0,shownCount).map(slot => <button key={keyOf(slot)} type="button" aria-label={dayFormatter.format(slot.start)+", "+intervalLabel(slot)+", "+roomLabel(slot.room)} aria-pressed={keyOf(slot)===selectedKey} data-testid="availability-candidate" className={"grid w-full grid-cols-[minmax(0,1fr)_112px_minmax(0,1fr)] items-center gap-2 rounded-lg border px-2 py-2.5 text-left text-xs transition focus-visible:outline-2 focus-visible:outline-blue-500 "+(keyOf(slot)===selectedKey ? "border-blue-300 bg-blue-50 text-blue-900" : "border-transparent text-slate-700 hover:bg-slate-50")} onClick={()=>setSelectedKey(keyOf(slot))}>
                  <span className="capitalize">{dayFormatter.format(slot.start)}</span><span className="font-semibold tabular-nums">{intervalLabel(slot)}</span><span className="break-words">{roomLabel(slot.room)}</span>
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
