"use client"

import {useState} from "react"
import type {Procedure} from "@/entities/procedure"
import {Cancel01StrokeRoundedIcon as X} from "@/shared/lib/icons"
import {Button} from "@/shared/ui/shadcn/button"
import {Input} from "@/shared/ui/shadcn/input"
import {Label} from "@/shared/ui/shadcn/label"
import {Switch} from "@/shared/ui/shadcn/switch"
import {TooltipProvider} from "@/shared/ui/shadcn/tooltip"
import {ProcedureColumnHelp} from "./procedure-column-help"

const NUMBER_LIMITS = {
  durationMinutes: {min: 1, max: 420},
  preparationMinutes: {min: 0, max: 419},
  minIntervalDays: {min: 0, max: 364},
  defaultWeeklyCount: {min: 1, max: 7},
  defaultSessionCount: {min: 1, max: 365},
} as const

// Keep each procedure property in its own column so headers align directly
// with the corresponding switch in every row.
const catalogGrid = {display: "grid", gridTemplateColumns: "minmax(170px,1.3fr) 82px 82px 78px 80px 92px minmax(110px,.8fr) minmax(134px,.9fr) minmax(134px,.9fr) 30px", columnGap: 6, alignItems: "center"} as const


type NumberField = keyof typeof NUMBER_LIMITS
type ProcedureFilter = "all" | "relaxing" | "optional"

const FILTERS: {value: ProcedureFilter; label: string}[] = [
  {value: "all", label: "Все"},
  {value: "relaxing", label: "Расслабляющие"},
  {value: "optional", label: "Дополнительные"},
]

type ProcedureCatalogProps = {
  procedures: Procedure[]
  onUpdateProcedureAction: (id: string, changes: Partial<Procedure>) => void
  onRemoveProcedureAction: (id: string) => void
}

export const ProcedureCatalog = (props: ProcedureCatalogProps) => {
  const {procedures, onUpdateProcedureAction, onRemoveProcedureAction} = props
  const [numberDrafts, setNumberDrafts] = useState<Record<string, string>>({})
  const [searchQuery, setSearchQuery] = useState("")
  const [activeFilter, setActiveFilter] = useState<ProcedureFilter>("all")

  const normalizedQuery = searchQuery.trim().toLocaleLowerCase("ru")
  const visibleProcedures = procedures.filter((procedure) => {
    const matchesQuery = !normalizedQuery || [procedure.name, procedure.room ?? ""]
      .some((value) => value.toLocaleLowerCase("ru").includes(normalizedQuery))
    const matchesFilter = activeFilter === "all" ||
      (activeFilter === "relaxing" ? procedure.isRelaxing : Boolean(procedure.isOptional))
    return matchesQuery && matchesFilter
  })
  const hasActiveFilters = Boolean(normalizedQuery) || activeFilter !== "all"
  const resetFilters = () => {
    setSearchQuery("")
    setActiveFilter("all")
  }

  const getDraftKey = (procedureId: string, field: NumberField) => `${procedureId}:${field}`
  const getNumberValue = (procedure: Procedure, field: NumberField) =>
    numberDrafts[getDraftKey(procedure.id, field)] ?? (field === "minIntervalDays" ? procedure.minIntervalDays - 1 : procedure[field])

  const clearNumberDraft = (procedureId: string, field: NumberField) => {
    const key = getDraftKey(procedureId, field)
    setNumberDrafts((previous) => {
      if (!(key in previous)) return previous
      const next = {...previous}
      delete next[key]
      return next
    })
  }

  const updateNumber = (procedureId: string, field: NumberField, rawValue: string) => {
    const value = Number(rawValue)
    const {min, max} = NUMBER_LIMITS[field]
    const selectedProcedure = procedures.find((item) => item.id === procedureId)
    const combinedMinutes = field === "durationMinutes" ? value + (selectedProcedure?.preparationMinutes ?? 0) : field === "preparationMinutes" ? value + (selectedProcedure?.durationMinutes ?? 0) : 0
    const isValid = /^\d+$/.test(rawValue) && Number.isSafeInteger(value) && value >= min && value <= max && (!combinedMinutes || combinedMinutes <= 420)

    if (!isValid) {
      setNumberDrafts((previous) => ({...previous, [getDraftKey(procedureId, field)]: rawValue}))
      return
    }

    clearNumberDraft(procedureId, field)
    onUpdateProcedureAction(procedureId, {[field]: field === "minIntervalDays" ? value + 1 : value})
  }

  return (
    <TooltipProvider delay={250}>
    <section aria-label="Каталог процедур" className="relative min-h-0 min-w-0 flex-1">
    <section className="flex h-full min-h-0 flex-col overflow-hidden rounded-[18px] border border-site-border bg-site-surface shadow-[0_1px_2px_rgb(15_23_42_/_3%),0_8px_24px_rgb(15_23_42_/_3%)]">
          <div className="shrink-0 border-b border-slate-200/80 bg-white p-3 sm:px-4">
            <div className="flex min-w-0 flex-col gap-2.5 sm:flex-row sm:items-center sm:justify-between">
              <div className="min-w-0 sm:w-full sm:max-w-sm">
                <Input aria-label="Поиск процедур" className="h-10 w-full rounded-xl border-slate-200 bg-slate-50/60 text-sm focus-visible:bg-white" onChange={(event) => setSearchQuery(event.target.value)} placeholder="Название процедуры или кабинет" type="search" value={searchQuery}/>
              </div>
              <div aria-label="Фильтр процедур" className="flex min-w-0 flex-wrap items-center gap-1.5" role="group">
                {FILTERS.map((filter) => {
                  const count = filter.value === "all" ? procedures.length : procedures.filter((procedure) => filter.value === "relaxing" ? procedure.isRelaxing : procedure.isOptional).length
                  const selected = activeFilter === filter.value
                  return <Button aria-pressed={selected} className={`h-9 rounded-lg px-3 text-xs font-medium ${selected ? "shadow-sm" : "border-slate-200 bg-white text-slate-600 hover:bg-slate-50"}`} key={filter.value} onClick={() => setActiveFilter(filter.value)} size="sm" type="button" variant={selected ? "default" : "outline"}>
                    {filter.label}<span className={`ml-1 tabular-nums ${selected ? "text-white/75" : "text-slate-400"}`}>{count}</span>
                  </Button>
                })}
              </div>
            </div>
            <div className="mt-2 flex min-h-5 items-center justify-between gap-2 text-xs text-slate-500">
              <span aria-live="polite">Показано {visibleProcedures.length} из {procedures.length}</span>
              {hasActiveFilters && <button className="shrink-0 font-medium text-blue-700 underline-offset-2 hover:underline" onClick={resetFilters} type="button">Сбросить поиск и фильтры</button>}
            </div>
          </div>
          <div aria-label="Прокрутка каталога процедур" className="min-h-0 min-w-0 flex-1 overflow-auto overscroll-contain" data-testid="procedure-catalog-scroll" tabIndex={0}>
          <div className="flex min-h-full w-full flex-col" style={{minWidth: 1080}}>
        {procedures.length > 0 && <div aria-label="Заголовки столбцов каталога процедур" className="procedure-catalog-header sticky top-0 z-20 shrink-0 border-b border-slate-200 bg-slate-50/95 px-4 py-2.5 text-[11px] font-semibold text-slate-600" data-testid="procedure-catalog-header" style={catalogGrid}>
            <span className="sticky left-4 z-30 bg-slate-50/95 pr-2">Название</span>
            <ProcedureColumnHelp field="duration" />
            <ProcedureColumnHelp field="preparation" />
            <ProcedureColumnHelp field="interval" />
            <ProcedureColumnHelp field="weekly" />
            <ProcedureColumnHelp field="sessions" />
            <ProcedureColumnHelp field="room" />
            <ProcedureColumnHelp field="relaxing" />
            <ProcedureColumnHelp field="optional" />
            <span className="sr-only">Удалить</span>
        </div>}
          <div className="divide-y divide-slate-100">
        {visibleProcedures.length ? visibleProcedures.map((procedure) => <article className="group min-w-0 border-b border-slate-100 px-4 py-3 transition-colors last:border-b-0 focus-within:bg-blue-50/30 hover:bg-slate-50/70" data-procedure-row="true" style={catalogGrid} key={procedure.id}>
          <div className="sticky left-4 z-10 min-w-0 bg-white pr-2 shadow-[3px_0_5px_-5px_rgba(15,23,42,0.45)] group-focus-within:bg-blue-50/30 group-hover:bg-slate-50">
            <Input aria-label="Название процедуры" className="h-10 min-w-0 rounded-xl border-slate-200 bg-white px-3 text-sm font-medium" maxLength={480} onChange={(event) => onUpdateProcedureAction(procedure.id, {name: event.target.value})} value={procedure.name}/>
          </div>
          <Label className="flex min-w-0 items-center gap-2 text-sm text-slate-500">
            <Input aria-invalid={getDraftKey(procedure.id, "durationMinutes") in numberDrafts} aria-label={`Продолжительность процедуры ${procedure.name}, минут`} className="h-10 w-full min-w-0 flex-1 rounded-xl border-slate-200 px-2 text-sm text-slate-900" max={420} min={1} onBlur={() => clearNumberDraft(procedure.id, "durationMinutes")} onChange={(event) => updateNumber(procedure.id, "durationMinutes", event.target.value)} step={1} title="От 1 до 420 минут, вместе с подготовкой не более 420" type="number" value={getNumberValue(procedure, "durationMinutes")}/>
          </Label>
          <Label className="flex min-w-0 items-center gap-2 text-sm text-slate-500">
            <Input aria-invalid={getDraftKey(procedure.id, "preparationMinutes") in numberDrafts} aria-label={`Время подготовки к процедуре ${procedure.name}, минут`} className="h-10 w-full min-w-0 flex-1 rounded-xl border-slate-200 px-2 text-sm text-slate-900" max={419} min={0} onBlur={() => clearNumberDraft(procedure.id, "preparationMinutes")} onChange={(event) => updateNumber(procedure.id, "preparationMinutes", event.target.value)} step={1} title={`Всего в расписании: ${procedure.durationMinutes + procedure.preparationMinutes} мин`} type="number" value={getNumberValue(procedure, "preparationMinutes")}/>
          </Label>
          <Label className="flex min-w-0 items-center gap-2 text-sm text-slate-500">
            <Input aria-invalid={getDraftKey(procedure.id, "minIntervalDays") in numberDrafts} aria-label={`Дней перерыва между процедурами ${procedure.name}`} className="h-10 w-full min-w-0 flex-1 rounded-xl border-slate-200 px-2 text-sm text-slate-900" max={364} min={0} onBlur={() => clearNumberDraft(procedure.id, "minIntervalDays")} onChange={(event) => updateNumber(procedure.id, "minIntervalDays", event.target.value)} step={1} title="0 — можно проводить каждый день" type="number" value={getNumberValue(procedure, "minIntervalDays")}/>
          </Label>
          <Label className="flex min-w-0 items-center gap-2 text-sm text-slate-500">
            <Input aria-invalid={getDraftKey(procedure.id, "defaultWeeklyCount") in numberDrafts} aria-label={`Количество процедур ${procedure.name} в неделю по умолчанию`} className="h-10 w-full min-w-0 flex-1 rounded-xl border-slate-200 px-2 text-sm text-slate-900" max={7} min={1} onBlur={() => clearNumberDraft(procedure.id, "defaultWeeklyCount")} onChange={(event) => updateNumber(procedure.id, "defaultWeeklyCount", event.target.value)} step={1} title="От 1 до 7 процедур в неделю" type="number" value={getNumberValue(procedure, "defaultWeeklyCount")}/>
          </Label>
          <Label className="flex min-w-0 items-center gap-2 text-sm text-slate-500">
            <Input aria-invalid={getDraftKey(procedure.id, "defaultSessionCount") in numberDrafts} aria-label={`Количество сеансов процедуры ${procedure.name} по умолчанию на курс`} className="h-10 w-full min-w-0 flex-1 rounded-xl border-slate-200 px-2 text-sm text-slate-900" max={365} min={1} onBlur={() => clearNumberDraft(procedure.id, "defaultSessionCount")} onChange={(event) => updateNumber(procedure.id, "defaultSessionCount", event.target.value)} step={1} title="От 1 до 365 сеансов на курс; не более дней пребывания пациента" type="number" value={getNumberValue(procedure, "defaultSessionCount")}/>
          </Label>
          <Label className="flex min-w-0 items-center gap-2 text-sm text-slate-500">
            <Input aria-label={`Кабинет процедуры ${procedure.name}`} className="h-10 w-full min-w-0 flex-1 rounded-xl border-slate-200 px-2 text-sm text-slate-900" maxLength={80} onChange={(event) => onUpdateProcedureAction(procedure.id, {room: event.target.value})} placeholder="Без кабинета" title="Необязательное поле: пустой кабинет — общий график организации" value={procedure.room ?? ""}/>
          </Label>
          <Label className="flex min-w-0 items-center gap-1.5 whitespace-nowrap text-[11px] font-medium text-slate-600"><Switch aria-label={`Расслабляющая процедура: ${procedure.name}`} checked={procedure.isRelaxing} onCheckedChange={(checked) => onUpdateProcedureAction(procedure.id, {isRelaxing: checked})} size="sm"/>Расслабляющая</Label>
          <Label className="flex min-w-0 items-center gap-1.5 whitespace-nowrap text-[11px] font-medium text-slate-600"><Switch aria-label={`Дополнительная процедура: ${procedure.name}`} checked={Boolean(procedure.isOptional)} onCheckedChange={(checked) => onUpdateProcedureAction(procedure.id, {isOptional: checked})} size="sm"/>Дополнительная</Label>
          <Button aria-label={`Удалить ${procedure.name}`} className="size-9 justify-self-end rounded-lg text-slate-400 hover:bg-red-50 hover:text-red-600 sm:justify-self-center" onClick={() => onRemoveProcedureAction(procedure.id)} size="icon" type="button" variant="ghost"><X className="size-4"/></Button>
        </article>) : procedures.length > 0 ? <div className="flex flex-col items-center gap-2 px-4 py-12 text-center" data-testid="procedure-catalog-no-results">
          <p className="text-sm font-medium text-slate-700">Процедуры не найдены</p>
          <p className="text-xs text-slate-500">Измените поисковый запрос или выберите другой фильтр.</p>
          <Button className="mt-1" onClick={resetFilters} size="sm" type="button" variant="outline">Сбросить поиск и фильтры</Button>
        </div> : <p className="p-6 text-center text-sm text-slate-500">Каталог пуст. Добавьте процедуру, чтобы продолжить.</p>}
          </div>
          </div>
        </div>
      </section>
    </section>
    </TooltipProvider>
  )
}
