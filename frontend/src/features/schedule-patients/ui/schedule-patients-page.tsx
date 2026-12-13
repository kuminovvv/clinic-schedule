"use client"

import Link from "next/link"
import {useRouter} from "next/navigation"
import {type MouseEvent} from "react"
import {Add01StrokeRoundedIcon as Plus} from "@/shared/lib/icons"
import type {Procedure} from "@/entities/procedure"
import {Button} from "@/shared/ui/shadcn/button"
import type {SavedDayPlan} from "../model/types"
import {PatientSelectionPanel} from "./patient-selection-panel"
import {ProcedureCatalog} from "./procedure-catalog"
import {ScheduleWarningsPanel} from "./schedule-warnings-panel"
import {useSchedulePatients} from "./use-schedule-patients"

type Props = {
    procedures: Procedure[]
    catalogRevision: number
    initialPlan: SavedDayPlan
    tab: "patients" | "procedures"
}

export const SchedulePatientsPage = ({procedures, catalogRevision, initialPlan, tab}: Props) => {
    const router = useRouter()
    const {plans, planId, planName, procedureDrafts, selectedPatientNumber, setSelectedPatientNumber, planIssues, planConflict, isGenerating, procedureSaveError, procedureSaving, catalogConflict, retryProcedureSave, addPatient, removePatient, changeSeverity, changeTreatmentRange, changeProcedureCount, changeProcedurePrerequisite, toggleProcedure, updateProcedure, addProcedure, removeProcedure, validProcedures, flushProcedureSaves, flushPlanSaves, submit, feedback, confirmGeneration, selectedManualAppointmentIds, manualSelectionDirty, changeManualSelection, refreshManualPreview} = useSchedulePatients({procedures, catalogRevision, initialPlan})
    const handleTabNavigation = async (event: MouseEvent<HTMLAnchorElement>, href: string) => {
        if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
        event.preventDefault()
        if (await flushProcedureSaves() && await flushPlanSaves()) router.push(href)
    }
    const view = tab
    return (
        <main className={`mx-auto flex w-full max-w-[1680px] flex-col px-5 py-6 text-site-text xl:px-8 ${view === "patients" ? "min-h-[calc(100svh-4rem)] overflow-visible lg:h-[calc(100svh-4rem)] lg:min-h-0 lg:overflow-hidden" : "h-[calc(100svh-4rem)] min-h-0 overflow-hidden"}`}>
            <section className="flex min-h-0 w-full flex-1 flex-col">
                <header className="mb-5 flex shrink-0 flex-wrap items-end justify-between gap-4">
                    <div>
                    <p className="text-[11px] font-semibold uppercase tracking-[0.08em] text-site-muted">Планирование</p>
                        <h1 className="mt-1 text-[26px] font-semibold tracking-tight text-slate-950">{view === "patients" ? "Курсы процедур" : "Каталог процедур"}</h1>
                        <p className="mt-1 text-sm text-slate-500">{view === "patients" ? "Назначьте процедуры пациентам и подготовьте расписание к расчёту." : "Настройте длительность, частоту и ограничения для расчёта расписания."}</p>
                        {view === "patients" && <p className="mt-1 text-xs text-slate-500">{planName}</p>}
                    </div>
                    {view === "patients" && (
                        <div className="flex flex-wrap items-center gap-2">
                            <Button className="h-10 rounded-xl bg-blue-600 px-4 font-semibold text-white shadow-sm shadow-blue-600/15 hover:bg-blue-700"
                                disabled={!plans.some((plan) => plan.procedureIds.length) || !validProcedures || planConflict || isGenerating}
                                onClick={submit} type="button">
                                {isGenerating ? "Составляем…" : "Составить расписание"}
                            </Button>
                        </div>
                    )}
                </header>

                <div className="mb-4 flex shrink-0 flex-col gap-3 rounded-2xl border border-slate-200/80 bg-white p-2 shadow-sm shadow-slate-900/[0.02] sm:flex-row sm:items-center sm:justify-between">
                    <nav aria-label="Раздел расписания" className="grid w-full grid-cols-2 gap-1 rounded-[16px] bg-slate-100 p-1 sm:inline-flex sm:w-auto">
                        {([
                            {key: "patients", label: "Пациенты", href: "/schedule/patients"},
                            {key: "procedures", label: "Каталог процедур", href: "/schedule/procedures"},
                        ] as const).map(({key, label, href}) => (
                            <Link
                                key={key}
                                href={href}
                                prefetch={false}
                                onClick={(event) => void handleTabNavigation(event, href)}
                                aria-current={view === key ? "page" : undefined}
                                className={`flex h-10 min-w-0 items-center justify-center rounded-xl px-3 text-center text-[13px] font-medium transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-blue-500 focus-visible:ring-offset-2 sm:px-5 sm:text-sm ${
                                    view === key
                                        ? "bg-blue-600 text-white shadow-sm"
                                        : "text-slate-600 hover:bg-white hover:text-slate-900 active:bg-slate-200"
                                }`}
                            >
                                {label}
                            </Link>
                        ))}
                    </nav>
                    <div className="flex flex-wrap items-center justify-end gap-2 sm:ml-auto">
                        {view === "procedures" && <span aria-live="polite" className={`text-xs ${procedureSaveError ? "text-red-700" : "text-slate-500"}`}>{catalogConflict ? "Каталог изменился в другом окне. Обновите страницу после проверки своих правок." : procedureSaveError ? "Не удалось сохранить каталог" : procedureSaving ? "Сохраняется…" : "Сохранено"}</span>}
                        {view === "procedures" && procedureSaveError && !catalogConflict && <Button size="sm" type="button" variant="outline" onClick={retryProcedureSave}>Повторить</Button>}
                        {view === "patients" && <ScheduleWarningsPanel report={feedback.notice?.report} stale={feedback.stale} blocked={planConflict} open={feedback.open} validationWarnings={planIssues}
                            busy={isGenerating} selectedManualAppointmentIds={selectedManualAppointmentIds} manualSelectionDirty={manualSelectionDirty}
                            onManualSelectionChangeAction={changeManualSelection} onRepreviewAction={() => void refreshManualPreview()}
                            onOpenChangeAction={feedback.setOpen} onConfirmAction={() => void confirmGeneration()}/>}
                        {view === "procedures" && (
                            <Button className="h-10 rounded-xl border-slate-200 px-4 font-semibold" onClick={addProcedure} type="button" variant="outline">
                                <Plus/>
                                Добавить процедуру
                            </Button>
                        )}
                    </div>
                </div>

                {view === "patients" ? (
                    <PatientSelectionPanel
                        planId={planId}
                        onAddPatientAction={addPatient}
                        onChangeSeverityAction={changeSeverity}
                        onChangeTreatmentRangeAction={changeTreatmentRange}
                        onChangeProcedureCountAction={changeProcedureCount}
                        onChangeProcedurePrerequisiteAction={changeProcedurePrerequisite}
                        onRemovePatientAction={removePatient}
                        onSelectPatientAction={setSelectedPatientNumber}
                        onToggleProcedureAction={toggleProcedure}
                        plans={plans}
                        procedures={procedureDrafts}
                        selectedPatientNumber={selectedPatientNumber}
                    />
                ) : (
                    <ProcedureCatalog
                        onRemoveProcedureAction={removeProcedure}
                        onUpdateProcedureAction={updateProcedure}
                        procedures={procedureDrafts}
                    />
                )}
            </section>
        </main>
    )
};
