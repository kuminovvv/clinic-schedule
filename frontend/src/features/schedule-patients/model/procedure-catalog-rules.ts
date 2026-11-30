import type {Procedure} from "@/entities/procedure"
import type {PatientPlan} from "./types"

export const catalogKey = (items: Procedure[]) => JSON.stringify(items.map((item) => [
  item.id, item.name, item.durationMinutes, item.preparationMinutes, item.isRelaxing,
  item.minIntervalDays, item.defaultWeeklyCount, item.defaultSessionCount,
  item.defaultPrerequisiteId, item.room, Boolean(item.isOptional),
]))

export const validateProcedureCatalog = (procedures: Procedure[]) => procedures.every((procedure) =>
  procedure.name.trim() && Number.isInteger(procedure.durationMinutes) && procedure.durationMinutes >= 1 && procedure.durationMinutes <= 420 &&
  Number.isInteger(procedure.preparationMinutes) && procedure.preparationMinutes >= 0 && procedure.durationMinutes + procedure.preparationMinutes <= 420 &&
  Number.isInteger(procedure.minIntervalDays) && procedure.minIntervalDays >= 1 && procedure.minIntervalDays <= 365 &&
  Number.isInteger(procedure.defaultWeeklyCount) && procedure.defaultWeeklyCount >= 1 && procedure.defaultWeeklyCount <= 7 &&
  Number.isInteger(procedure.defaultSessionCount) && procedure.defaultSessionCount >= 1 && procedure.defaultSessionCount <= 365 &&
  (!procedure.defaultPrerequisiteId || !procedure.isRelaxing && !procedure.isOptional &&
    procedures.some((candidate) => candidate.id === procedure.defaultPrerequisiteId && candidate.isRelaxing && !candidate.isOptional)) &&
  (procedure.room === undefined || procedure.room.trim().length <= 80),
)

export const removeProcedureFromPlan = (plan: PatientPlan, id: string): PatientPlan => ({
  ...plan,
  procedureIds: plan.procedureIds.filter((procedureId) => procedureId !== id),
  procedureCounts: Object.fromEntries(Object.entries(plan.procedureCounts).filter(([procedureId]) => procedureId !== id)),
  procedurePrerequisites: Object.fromEntries(Object.entries(plan.procedurePrerequisites ?? {}).filter(([targetId, prerequisiteId]) => targetId !== id && prerequisiteId !== id)),
  procedurePrerequisiteOverrides: Object.fromEntries(Object.entries(plan.procedurePrerequisiteOverrides ?? {}).filter(([targetId, prerequisiteId]) => targetId !== id && prerequisiteId !== id)),
  procedurePrerequisiteAlternatives: Object.fromEntries(Object.entries(plan.procedurePrerequisiteAlternatives ?? {}).filter(([targetId, ids]) => targetId !== id && !ids.includes(id))),
})

export const hasProcedureLinks = (procedures: Procedure[], plans: PatientPlan[], id: string) =>
  procedures.some((procedure) => procedure.defaultPrerequisiteId === id || (procedure.id === id && Boolean(procedure.defaultPrerequisiteId))) ||
  plans.some((plan) => Boolean(plan.procedurePrerequisites?.[id]) || Object.values(plan.procedurePrerequisites ?? {}).includes(id) ||
    Boolean(plan.procedurePrerequisiteOverrides?.[id]) || Object.values(plan.procedurePrerequisiteOverrides ?? {}).includes(id) ||
    Boolean(plan.procedurePrerequisiteAlternatives?.[id]) || Object.values(plan.procedurePrerequisiteAlternatives ?? {}).some(ids => ids.includes(id)))

export const hasIncompatiblePatientRole = (plans: PatientPlan[], id: string, relaxing: boolean) =>
  plans.some(plan =>
    Object.entries(plan.procedurePrerequisites ?? {}).some(([target, prep]) => relaxing ? target === id : prep === id) ||
    Object.entries(plan.procedurePrerequisiteOverrides ?? {}).some(([target, prep]) => relaxing ? target === id : prep === id) ||
    Object.entries(plan.procedurePrerequisiteAlternatives ?? {}).some(([target, ids]) => relaxing ? target === id : ids.includes(id)))
