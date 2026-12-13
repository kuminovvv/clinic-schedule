import { Tabs } from "@base-ui/react/tabs"
import {useRef, useState, type PointerEvent as ReactPointerEvent} from "react"
import {
  ArrowLeft01StandardIcon as ChevronLeft,
  ArrowRight01StandardIcon as ChevronRight,
  Add01StrokeRoundedIcon as Plus,
  Calendar03StrokeRoundedIcon as CalendarSearch,
} from "@/shared/lib/icons"
import { Button } from "@/shared/ui/shadcn/button"
import {DatePicker} from "@/shared/ui/shadcn/date-picker"
import {formatDateKey, formatWeekLabel} from "@/shared/lib/calendar-date"
import {getPatientColorMarkerStyle} from "./patient-colors"

type CalendarToolbarProps = {
  date: Date
  viewMode: "day" | "week" | "agenda" | "rooms"
  onChangeViewMode: (mode: "day" | "week" | "agenda" | "rooms") => void
  onSelectDate: (dateKey: string) => void
  onMoveWeek: (offset: number) => void
  onToday: () => void
  onCreate: () => void
  onExportPdf: () => void
  isExportDisabled: boolean
  isExportingPdf: boolean
  onFindAvailability: () => void
  onClearSchedule: () => void
  isClearingSchedule: boolean
  patientOptions: {key: string; patientNumber: number; label: string}[]
  selectedPatientKey: string | null
  onSelectPatient: (key: string | null) => void
}

const dateFormatter = new Intl.DateTimeFormat("ru-RU", {
  weekday: "long",
  day: "numeric",
  month: "long",
})

const patientTabClassName = "flex h-9 shrink-0 cursor-pointer items-center justify-center gap-2 whitespace-nowrap rounded-[10px] px-3.5 text-[13px] font-medium text-slate-500 outline-none transition-colors hover:text-slate-900 focus-visible:ring-2 focus-visible:ring-blue-500 focus-visible:ring-inset data-active:bg-white data-active:text-blue-700 data-active:shadow-sm"

export const CalendarToolbar = (props: CalendarToolbarProps) => {
  const {
    date,
    viewMode,
    onChangeViewMode,
    onSelectDate,
    onMoveWeek,
    onToday,
    onCreate,
    onExportPdf,
    isExportDisabled,
    isExportingPdf,
    onFindAvailability,
    onClearSchedule,
    isClearingSchedule,
    patientOptions,
    selectedPatientKey,
    onSelectPatient,
  } = props
  const pointerDrag = useRef<{id: number; x: number; scrollLeft: number; moved: boolean} | null>(null)
  const suppressTabClick = useRef(false)
  const [patientSearch, setPatientSearch] = useState("")
  const filteredPatientOptions = patientOptions.filter((option) => String(option.patientNumber).includes(patientSearch.trim()))
  const patientTabId = (key: string) => `calendar-patient-tab-${key.replace(/[^a-zA-Z0-9_-]/g, "-")}`

  const startScroll = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.pointerType !== "mouse" || event.button !== 0) return
    // If a captured drag produced no click, unblock the next real click here.
    suppressTabClick.current = false
    pointerDrag.current = {id: event.pointerId, x: event.clientX, scrollLeft: event.currentTarget.scrollLeft, moved: false}
  }
  const moveScroll = (event: ReactPointerEvent<HTMLDivElement>) => {
    const gesture = pointerDrag.current
    if (!gesture || gesture.id !== event.pointerId) return
    const delta = event.clientX - gesture.x
    if (!gesture.moved && Math.abs(delta) < 6) return
    if (!gesture.moved) {
      gesture.moved = true
      event.currentTarget.setPointerCapture(event.pointerId)
    }
    event.currentTarget.scrollLeft = gesture.scrollLeft - delta
  }
  const finishScroll = (event: ReactPointerEvent<HTMLDivElement>) => {
    const gesture = pointerDrag.current
    if (!gesture || gesture.id !== event.pointerId) return
    if (gesture.moved) {
      suppressTabClick.current = true
      // Keep suppression until the synthetic mouse click is received (or
      // a new pointer gesture starts). A timer races with the browser's
      // click dispatch and can accidentally activate the tab on release.
    }
    pointerDrag.current = null
    if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId)
  }
  return (
    <div className="bg-white">
      <section aria-label="Управление календарём" className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-100 bg-white px-6 py-5 xl:px-7">
          <nav aria-label="Навигация по календарю" className="flex min-w-0 items-center gap-3">
            <Button className="h-10 shrink-0 rounded-xl border-slate-200 bg-white px-4 text-[13px] font-semibold text-slate-700 shadow-none hover:bg-slate-50" onClick={onToday} variant="outline">
              Сегодня
            </Button>
            <div className="flex h-10 shrink-0 items-center rounded-xl border border-slate-200 bg-slate-50/70 p-0.5">
              <Button aria-label={viewMode === "day" ? "Предыдущий день" : "Предыдущая неделя"} className="size-8 rounded-lg text-slate-500 hover:bg-white hover:text-slate-900" onClick={() => onMoveWeek(-1)} variant="ghost">
                <ChevronLeft />
              </Button>
              <Button aria-label={viewMode === "day" ? "Следующий день" : "Следующая неделя"} className="size-8 rounded-lg text-slate-500 hover:bg-white hover:text-slate-900" onClick={() => onMoveWeek(1)} variant="ghost">
                <ChevronRight />
              </Button>
            </div>
            <div className="min-w-0 pl-1">
              <p className="text-[17px] font-semibold tracking-tight text-slate-950">{viewMode === "day" ? dateFormatter.format(date).replace(/^./, (value) => value.toLocaleUpperCase("ru-RU")) : formatWeekLabel(date)}</p>
              <p className="mt-0.5 truncate text-xs text-slate-500">{viewMode === "day" ? "Просмотр одного дня" : viewMode === "agenda" ? "Все записи недели по дням" : dateFormatter.format(date)}</p>
            </div>
            <DatePicker ariaLabel="Перейти к дате" className="h-10 w-[138px] rounded-xl border-slate-200 bg-white px-2.5 text-xs" dateKey={formatDateKey(date)} onChange={onSelectDate}/>
          </nav>
        <div aria-label="Режим отображения календаря" className="flex shrink-0 items-center rounded-xl bg-slate-100 p-1" role="group">
          <Button aria-pressed={viewMode === "week"} className={`h-8 rounded-lg px-3 text-xs font-semibold ${viewMode === "week" ? "bg-white text-slate-900 shadow-sm hover:bg-white" : "text-slate-500 hover:bg-transparent hover:text-slate-800"}`} onClick={() => onChangeViewMode("week")} variant="ghost">Неделя</Button>
          <Button aria-pressed={viewMode === "day"} className={`h-8 rounded-lg px-3 text-xs font-semibold ${viewMode === "day" ? "bg-white text-slate-900 shadow-sm hover:bg-white" : "text-slate-500 hover:bg-transparent hover:text-slate-800"}`} onClick={() => onChangeViewMode("day")} variant="ghost">День</Button>
          <Button aria-pressed={viewMode === "agenda"} className={`h-8 rounded-lg px-3 text-xs font-semibold ${viewMode === "agenda" ? "bg-white text-slate-900 shadow-sm hover:bg-white" : "text-slate-500 hover:bg-transparent hover:text-slate-800"}`} onClick={() => onChangeViewMode("agenda")} variant="ghost">По пациентам</Button>
          <Button aria-pressed={viewMode === "rooms"} className={`h-8 rounded-lg px-3 text-xs font-semibold ${viewMode === "rooms" ? "bg-white text-slate-900 shadow-sm hover:bg-white" : "text-slate-500 hover:bg-transparent hover:text-slate-800"}`} onClick={() => onChangeViewMode("rooms")} variant="ghost">По кабинетам</Button>
        </div>
        <div className="ml-auto flex max-w-full flex-wrap items-center justify-end gap-2">
          <Button data-testid="calendar-export-pdf" className="h-10 rounded-xl border-slate-200 bg-white px-3.5 text-[13px] font-semibold text-slate-700 shadow-none hover:bg-slate-50" disabled={isExportDisabled} onClick={onExportPdf} type="button" variant="outline">
            <span aria-hidden="true" className="rounded border border-slate-300 px-1 py-0.5 text-[9px] font-bold leading-none tracking-tight">PDF</span>
            <span className="hidden sm:inline">{isExportingPdf ? "Формируем…" : "Сформировать PDF"}</span>
            <span className="sm:hidden">{isExportingPdf ? "…" : "PDF"}</span>
          </Button>
          <Button data-testid="availability-open" className="h-10 rounded-xl border-blue-200 bg-blue-50/60 px-3.5 text-[13px] font-semibold text-blue-700 shadow-none hover:bg-blue-100" onClick={onFindAvailability} type="button" variant="outline">
            <CalendarSearch />
            Найти окно
          </Button>
          <Button className="h-10 rounded-xl border-slate-200 px-3.5 text-[13px] font-medium text-slate-500 shadow-none hover:border-red-200 hover:bg-red-50 hover:text-red-600" disabled={isClearingSchedule} onClick={onClearSchedule} type="button" variant="outline">
            Очистить
          </Button>
          <Button className="h-10 rounded-xl bg-blue-600 px-4 text-[13px] font-semibold text-white shadow-sm shadow-blue-600/20 hover:bg-blue-700" onClick={onCreate}>
            <Plus />
            Новая запись
          </Button>
        </div>
      </section>
      {viewMode !== "rooms" && patientOptions.length > 0 && (
        <section aria-label="Фильтры расписания" className="flex items-center gap-3 border-b border-slate-100 bg-slate-50/55 px-6 py-3 xl:px-7">
          <span className="shrink-0 text-[11px] font-semibold uppercase tracking-[0.08em] text-slate-400">Пациенты</span>
          <Tabs.Root
            className="min-w-0 flex-1"
            value={selectedPatientKey ?? "all"}
            onValueChange={(value) => {
              if (pointerDrag.current?.moved || suppressTabClick.current) return
              onSelectPatient(value === "all" ? null : value)
            }}
          >
            <div
              className="max-w-full cursor-grab select-none overflow-x-auto active:cursor-grabbing [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
              onPointerDown={startScroll}
              onPointerMove={moveScroll}
              onPointerUp={finishScroll}
              onPointerCancel={finishScroll}
              onKeyDownCapture={() => {suppressTabClick.current = false}}
              onClickCapture={(event) => {
                if (!suppressTabClick.current) return
                event.preventDefault()
                event.stopPropagation()
                suppressTabClick.current = false
              }}
            >
              <Tabs.List aria-label="Фильтр расписания по пациенту" className="flex min-w-max items-center gap-1 rounded-xl bg-slate-100 p-1">
                <Tabs.Tab id="calendar-patient-tab-all" aria-controls="calendar-appointments-panel" value="all" className={patientTabClassName}>Все пациенты</Tabs.Tab>
                {filteredPatientOptions.map((option) => (
                  <Tabs.Tab key={option.key} id={patientTabId(option.key)} aria-controls="calendar-appointments-panel" value={option.key} title={option.label} className={patientTabClassName}>
                    <span aria-hidden="true" className="inline-block size-2 rounded-full" style={getPatientColorMarkerStyle(option.patientNumber)}/>
                    {option.label}
                  </Tabs.Tab>
                ))}
              </Tabs.List>
            </div>
          </Tabs.Root>
          <input aria-label="Поиск пациента по номеру" className="h-9 w-40 shrink-0 rounded-xl border border-slate-200 bg-white px-3 text-xs text-slate-700 outline-none placeholder:text-slate-400 focus:border-blue-400 focus:ring-4 focus:ring-blue-100" inputMode="numeric" onChange={(event) => {
            const value = event.target.value.replace(/\D/g, "").slice(0, 6)
            setPatientSearch(value)
            if (value) {
              const matches = patientOptions.filter((option) => option.patientNumber === Number(value))
              if (matches.length === 1) onSelectPatient(matches[0].key)
            }
          }} placeholder="Найти № пациента" type="search" value={patientSearch}/>
          {patientSearch && filteredPatientOptions.length === 0 && <span className="shrink-0 text-xs text-slate-400">Не найден</span>}
          {patientSearch && filteredPatientOptions.length > 1 && <span className="shrink-0 text-xs text-slate-400">Выберите курс</span>}
        </section>
      )}
    </div>
  )
}
