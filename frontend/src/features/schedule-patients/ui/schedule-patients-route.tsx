import { SchedulePatientsPage } from "./schedule-patients-page"
import {getServerData, getServerDataWithRevision} from "@/shared/api/backend"
import type { Procedure } from "@/entities/procedure"
import type {SavedDayPlan} from "../model/types"

export const SchedulePatientsRoute = async ({ tab, selectedPatientNumber }: { tab: "patients" | "procedures"; selectedPatientNumber?: number }) => {
  const [catalog, initialPlan] = await Promise.all([
    getServerDataWithRevision<Procedure[]>("/v1/procedures"),
    getServerData<SavedDayPlan>("/v1/day-plans/active"),
  ])
  const plan = selectedPatientNumber !== undefined && initialPlan.plans.some((item) => item.patientNumber === selectedPatientNumber)
    ? {...initialPlan, selectedPatientNumber}
    : initialPlan
  return <SchedulePatientsPage key={`${initialPlan.planId ?? "active"}:${tab}:${selectedPatientNumber ?? ""}`} initialPlan={plan} procedures={catalog.data} catalogRevision={catalog.revision} tab={tab} />
}
