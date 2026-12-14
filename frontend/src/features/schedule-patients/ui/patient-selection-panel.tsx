"use client"

import {Fragment} from "react"
import type {PatientPlan, Severity} from "../model/types"
import type {Procedure} from "@/entities/procedure"
import {Add01StrokeRoundedIcon as Plus, Cancel01StrokeRoundedIcon as X} from "@/shared/lib/icons"
import {Button} from "@/shared/ui/shadcn/button"
import {Label} from "@/shared/ui/shadcn/label"
import {Input} from "@/shared/ui/shadcn/input"
import {Select, SelectContent, SelectItem, SelectTrigger, SelectValue} from "@/shared/ui/shadcn/select"
import {Switch} from "@/shared/ui/shadcn/switch"
import {PatientTreatmentRange} from "./patient-treatment-range"
import {PatientAbsenceControl} from "./patient-absence-control"
import {PatientPrerequisitePicker} from "./patient-prerequisite-picker"
import {formatDateLabel, inclusiveDayCount, parseDateKey} from "@/shared/lib/date-range"
import {requiredRelaxingSessions} from "../model/patient-plan-rules"

const severityLabels: Record<Severity, string> = {high: "Высокая", medium: "Средняя", low: "Низкая"}
const compactDateLabel = (dateKey: string) => {
  const date = parseDateKey(dateKey)
  return date ? new Intl.DateTimeFormat("ru-RU", {day: "numeric", month: "short"}).format(date) : dateKey
}
const formatSessionCount = (count: number) => {
  const category = new Intl.PluralRules("ru-RU").select(count)
  const unit = category === "one" ? "сеанс" : category === "few" ? "сеанса" : "сеансов"
  return `${count} ${unit}`
}

type PatientSelectionPanelProps = {
	planId: string
  plans: PatientPlan[]
  procedures: Procedure[]
  selectedPatientNumber: number | null
  onSelectPatientAction: (patientNumber: number | null) => void
  onAddPatientAction: () => void
  onRemovePatientAction: (patientNumber: number) => void
  onChangeSeverityAction: (patientNumber: number, severity: Severity) => void
	onChangeTreatmentRangeAction: (patientNumber: number, arrivalDate: string, departureDate: string) => void
  onChangeProcedureCountAction: (patientNumber: number, procedureId: string, count: number) => void
  onChangeProcedurePrerequisiteAction: (patientNumber: number, procedureId: string, prerequisiteId: string | string[] | null) => void
  onToggleProcedureAction: (procedureId: string, checked: boolean) => void
}

export const PatientSelectionPanel = (props: PatientSelectionPanelProps) => {
  const {planId, plans, procedures, selectedPatientNumber, onSelectPatientAction, onAddPatientAction, onRemovePatientAction, onChangeSeverityAction, onChangeTreatmentRangeAction, onChangeProcedureCountAction, onChangeProcedurePrerequisiteAction, onToggleProcedureAction} = props
  const selectedPlan = plans.find((plan) => plan.patientNumber === selectedPatientNumber)
  const treatmentDays = selectedPlan ? inclusiveDayCount(selectedPlan.arrivalDate, selectedPlan.departureDate) : 0
  const datesReady = treatmentDays >= 1 && treatmentDays <= 365
  const requiredRelaxing = selectedPlan ? requiredRelaxingSessions(selectedPlan) : {}
  const relaxingOptions = procedures.filter((procedure) => procedure.isRelaxing && !procedure.isOptional)
  const assignedProcedures = selectedPlan ? procedures.filter((procedure) => selectedPlan.procedureIds.includes(procedure.id)) : []
  const unassignedProcedures = selectedPlan ? procedures.filter((procedure) => !selectedPlan.procedureIds.includes(procedure.id)) : []

  const renderProcedure = (plan: PatientPlan, procedure: Procedure, selected: boolean) => {
    const count = plan.procedureCounts[procedure.id] ?? 1
    const automaticallyAssigned = selected && procedure.isRelaxing && (requiredRelaxing[procedure.id] ?? 0) > 0
    return <div className={`group min-w-0 rounded-lg border px-3 py-2.5 text-sm text-slate-700 transition-colors ${selected ? "border-blue-200 bg-blue-50/45" : "border-slate-200 bg-white hover:bg-slate-50"}`} data-testid={`patient-procedure-${procedure.id}`} key={procedure.id}>
      <div className="flex min-w-0 items-center gap-2">
        <Switch aria-label={`Процедура: ${procedure.name}`} checked={selected} onCheckedChange={(checked) => onToggleProcedureAction(procedure.id, checked)} size="sm"/>
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <span className="block min-w-0 truncate font-medium" title={procedure.name}>{procedure.name}</span>
          {procedure.isOptional && <span aria-label="Дополнительная процедура, назначается только в свободные окна" className="shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium leading-none text-slate-500" data-testid={`patient-procedure-optional-${procedure.id}`} title="Дополнительная процедура · только в свободные окна">доп.</span>}
        </div>
        {selected && <Label className="flex shrink-0 items-center gap-1 text-xs" title={automaticallyAssigned ? `Для связанных процедур требуется минимум ${requiredRelaxing[procedure.id]} сеансов.` : undefined}>{procedure.isOptional ? "До сеансов" : "Сеансов"}
          <Input aria-label={`Количество сеансов: ${procedure.name}`} className="h-8 w-16 rounded-md px-2 text-sm" type="number" step={1} min={automaticallyAssigned ? requiredRelaxing[procedure.id] : 1} max={365} value={count} onChange={(event) => onChangeProcedureCountAction(plan.patientNumber, procedure.id, Number(event.target.value))}/>
        </Label>}
      </div>
      {automaticallyAssigned && <p className="mt-1 pl-7 text-xs text-slate-500">Для подготовки нужно не меньше {requiredRelaxing[procedure.id]} сеансов.</p>}
      {selected && plan.severity === "high" && !procedure.isOptional && !procedure.isRelaxing && (relaxingOptions.length > 0 || plan.procedurePrerequisites?.[procedure.id]) && <div className="mt-2 pl-7">
        <Label className="mb-1 block text-xs text-slate-600">Подготовка перед процедурой</Label>
        <PatientPrerequisitePicker plan={plan} procedure={procedure} options={relaxingOptions}
          onChangeAction={value => onChangeProcedurePrerequisiteAction(plan.patientNumber, procedure.id, value)}/>
        {Boolean(plan.procedurePrerequisiteAlternatives?.[procedure.id]?.length) && <p className="mt-1 text-xs text-muted-foreground">Одна из выбранных · число сеансов каждого вида задаётся отдельно.</p>}
      </div>}
    </div>
  }

  return (
    <div className="grid gap-4 lg:min-h-0 lg:flex-1 lg:grid-cols-[minmax(18rem,22rem)_minmax(0,1fr)] lg:grid-rows-1" data-testid="patient-selection-layout">
      <aside aria-label="Список пациентов" className="flex min-h-0 flex-col rounded-[20px] bg-white p-3">
        <div className="mb-3 flex items-center justify-between gap-2">
          <div><h2 className="text-sm font-semibold tracking-tight">Пациенты</h2><p className="text-xs text-slate-500">{plans.length} в списке</p></div>
          <Button className="h-8 rounded-lg px-2.5 text-xs" onClick={onAddPatientAction} type="button" variant="outline"><Plus/>Добавить</Button>
        </div>
        <div className="max-h-[35vh] space-y-2 overflow-y-auto pr-1 lg:min-h-0 lg:max-h-none lg:flex-1" data-testid="patient-list">
          {plans.map((plan) => {
            const isSelected = plan.patientNumber === selectedPatientNumber
            const sessionCount = plan.procedureIds.reduce((sum, id) => sum + (plan.procedureCounts[id] ?? 1), 0)
            const dateRange = `${formatDateLabel(plan.arrivalDate)} — ${formatDateLabel(plan.departureDate)}`
            return (
              <div className={`rounded-lg border p-2 ${isSelected ? "border-blue-200 bg-blue-50/60" : "border-slate-200 bg-white"}`} data-testid={`patient-row-${plan.patientNumber}`} key={plan.patientNumber}>
                <div className="flex min-w-0 items-center gap-1">
                  <Button aria-pressed={isSelected} className="h-auto min-w-0 flex-1 justify-start rounded-md px-2 py-1.5 text-left hover:bg-white/80" onClick={() => onSelectPatientAction(plan.patientNumber)} type="button" variant="ghost">
                    <span className="min-w-0"><span className="block whitespace-nowrap text-sm font-medium">Пациент {plan.patientNumber}</span><span className="block truncate text-xs font-normal text-slate-500" title={`${dateRange} · ${formatSessionCount(sessionCount)}`}>{compactDateLabel(plan.arrivalDate)} — {compactDateLabel(plan.departureDate)} · {formatSessionCount(sessionCount)}</span></span>
                  </Button>
                  <Select onValueChange={(value) => value && onChangeSeverityAction(plan.patientNumber, value as Severity)} value={plan.severity}>
                    <SelectTrigger aria-label={`Степень тяжести: пациент ${plan.patientNumber}`} className="h-8 w-25 shrink-0 rounded-md border-slate-200 bg-white px-2 text-xs"><SelectValue>{severityLabels[plan.severity]}</SelectValue></SelectTrigger>
                    <SelectContent>{(Object.keys(severityLabels) as Severity[]).map((level) => <SelectItem key={level} value={level}>{severityLabels[level]}</SelectItem>)}</SelectContent>
                  </Select>
                  <Button aria-label={`Убрать пациента ${plan.patientNumber} из рабочего плана`} className="size-8 shrink-0 rounded-md text-slate-400 hover:bg-red-50 hover:text-red-600" onClick={() => onRemovePatientAction(plan.patientNumber)} size="icon" title="Убрать из рабочего плана" type="button" variant="ghost"><X className="size-4"/></Button>
                </div>
              </div>
            )
          })}
          {!plans.length && <div className="flex flex-col items-center rounded-lg border border-dashed border-slate-300 px-3 py-6 text-center">
            <p className="text-sm text-slate-500">Пока нет пациентов в рабочем плане.</p>
            <Button className="mt-3 h-8 rounded-lg px-2.5 text-xs" onClick={onAddPatientAction} type="button" variant="outline"><Plus/>Добавить пациента</Button>
          </div>}
        </div>
      </aside>
      <section aria-label="Назначение процедур" className="flex min-h-0 min-w-0 flex-col rounded-[20px] bg-white p-3 sm:p-4" data-testid="patient-workspace">
        {selectedPlan ? <Fragment key={selectedPlan.patientNumber}>
          <div className="mb-4 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-3">
            <div className="min-w-0">
              <h2 aria-label={`Процедуры пациента ${selectedPlan.patientNumber}`} className="text-base font-semibold tracking-tight text-slate-950">Пациент {selectedPlan.patientNumber}</h2>
              <p className="mt-0.5 text-xs text-slate-500">Настройка курса процедур</p>
            </div>
          </div>
	          <PatientTreatmentRange
	            arrivalDate={selectedPlan.arrivalDate}
	            departureDate={selectedPlan.departureDate}
	            onChange={(arrivalDate, departureDate) => onChangeTreatmentRangeAction(selectedPlan.patientNumber, arrivalDate, departureDate)}
	          />
          {datesReady ? <>
          {planId && selectedPlan.courseId && <PatientAbsenceControl key={`${planId}:${selectedPlan.courseId}:${selectedPlan.patientNumber}:${selectedPlan.arrivalDate}:${selectedPlan.departureDate}`} planId={planId} courseId={selectedPlan.courseId} patientNumber={selectedPlan.patientNumber} arrivalDate={selectedPlan.arrivalDate} departureDate={selectedPlan.departureDate}/>}
          <div className="mb-1 mt-1 flex flex-wrap items-end justify-between gap-2">
            <div>
              <h3 className="text-sm font-semibold tracking-tight text-slate-900">Процедуры</h3>
              <p className="mt-0.5 text-xs text-slate-500">Выберите виды процедур и задайте количество сеансов.</p>
            </div>
            <span className="text-xs text-slate-500">Назначено: {assignedProcedures.length} из {procedures.length}</span>
          </div>
          <div className="mt-1 max-h-none overflow-visible lg:min-h-0 lg:max-h-none lg:flex-1 lg:overflow-y-auto" data-testid="patient-procedure-scroll">
            {procedures.length ? <div className="space-y-4" data-testid="patient-procedure-grid">
              <section aria-label="Назначенные процедуры" className="min-w-0" data-testid="patient-assigned-procedures">
                <div className="mb-1 flex items-center justify-between gap-2">
                  <h4 className="text-xs font-semibold text-slate-700">Назначенные</h4>
                  <span className="text-[11px] text-slate-400">{assignedProcedures.length}</span>
                </div>
                {assignedProcedures.length ? <div className="grid gap-2 xl:grid-cols-2">{assignedProcedures.map((procedure) => renderProcedure(selectedPlan, procedure, true))}</div> : <p className="px-2 py-3 text-xs text-slate-400">Нет назначенных процедур.</p>}
              </section>
              <section aria-label="Не назначенные процедуры" className="min-w-0 border-t border-slate-100 pt-3" data-testid="patient-unassigned-procedures">
                <div className="mb-1 flex items-center justify-between gap-2">
                  <h4 className="text-xs font-semibold text-slate-700">Не назначенные</h4>
                  <span className="text-[11px] text-slate-400">{unassignedProcedures.length}</span>
                </div>
                {unassignedProcedures.length ? <div className="grid gap-2 xl:grid-cols-2">{unassignedProcedures.map((procedure) => renderProcedure(selectedPlan, procedure, false))}</div> : <p className="px-2 py-3 text-xs text-slate-400">Все процедуры назначены.</p>}
              </section>
            </div> : <p className="px-3 py-8 text-center text-sm text-slate-500">В каталоге пока нет процедур. Добавьте их в разделе «Каталог процедур».</p>}
          </div>
          </> : <div className="flex min-h-40 items-center justify-center rounded-xl bg-slate-50 px-5 text-center text-sm text-slate-600">Сначала выберите даты поступления и выезда. После этого станут доступны процедуры пациента.</div>}
        </Fragment> : <div className="flex min-h-48 flex-col items-center justify-center text-center">
          <span className="flex size-12 items-center justify-center rounded-2xl bg-slate-100 text-slate-400"><Plus className="size-5"/></span>
          <p className="mt-3 text-sm font-semibold text-slate-700">Назначения пациента</p>
          <p className="mt-1 max-w-xs text-xs leading-5 text-slate-500">Выберите пациента слева или добавьте нового, чтобы настроить курс процедур.</p>
        </div>}
      </section>
    </div>
  )
}
