export type DraftPlacement = {patientNumber: number; procedureId: string; startAt: string}
export type DraftSeed = {basis: string; placements: DraftPlacement[]}

export type DraftAppointment = DraftPlacement & {
  id: string
  title: string
  endAt: string
  description: string
  color: "blue" | "teal" | "orange" | "purple"
  status: "scheduled"
  generatedByPlanner: true
  manuallyModified?: boolean
  optional?: boolean
  room?: string
  sourcePlanDate?: string
}

const isObject = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value)

export const isDateKey = (value: unknown): value is string => {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false
  const date = new Date(value + "T00:00:00Z")
  return !Number.isNaN(date.getTime()) && date.toISOString().slice(0, 10) === value
}

export const isWallTime = (value: unknown): value is string =>
  typeof value === "string" && /^\d{4}-\d{2}-\d{2}T(?:[01]\d|2[0-3]):[0-5]\d$/.test(value) && isDateKey(value.slice(0, 10))

const nonempty = (value: unknown): value is string => typeof value === "string" && Boolean(value.trim())

const isDraftAppointment = (value: unknown): value is DraftAppointment => {
  if (!isObject(value)) return false
  return nonempty(value.id) && nonempty(value.title) && typeof value.description === "string" &&
    typeof value.patientNumber === "number" && Number.isSafeInteger(value.patientNumber) && value.patientNumber > 0 &&
    nonempty(value.procedureId) && isWallTime(value.startAt) && isWallTime(value.endAt) && value.endAt > value.startAt &&
    (value.color === "blue" || value.color === "teal" || value.color === "orange" || value.color === "purple") &&
    value.status === "scheduled" && value.generatedByPlanner === true &&
    (value.optional === undefined || typeof value.optional === "boolean") &&
    (value.manuallyModified === undefined || typeof value.manuallyModified === "boolean") &&
    (value.room === undefined || typeof value.room === "string") &&
    (value.sourcePlanDate === undefined || isDateKey(value.sourcePlanDate))
}

export const parseDraftAppointments = (value: unknown): DraftAppointment[] | undefined => {
  if (!Array.isArray(value) || !value.every(isDraftAppointment)) return undefined
  if (new Set(value.map(item => item.id)).size !== value.length) return undefined
  if (new Set(value.map(item => JSON.stringify([item.patientNumber, item.procedureId, item.startAt]))).size !== value.length) return undefined
  return value
}

export const parseDraftSeed = (basis: unknown, graph: unknown, protectedCounts: unknown, scheduled: number, optional: number): DraftSeed | undefined => {
  if (typeof basis !== "string" || !/^[a-f0-9]{64}$/.test(basis)) return undefined
  if (!isObject(protectedCounts)) return undefined
  const {mandatory: fixedMandatory, optional: fixedOptional} = protectedCounts
  if (typeof fixedMandatory !== "number" || !Number.isSafeInteger(fixedMandatory) || fixedMandatory < 0 ||
      typeof fixedOptional !== "number" || !Number.isSafeInteger(fixedOptional) || fixedOptional < 0) return undefined
  const appointments = parseDraftAppointments(graph)
  if (!appointments) return undefined
  const mandatory = appointments.filter(item => !item.optional)
  if (mandatory.length + fixedMandatory !== scheduled || scheduled > 3000 ||
      appointments.length - mandatory.length + fixedOptional !== optional) return undefined
  return {basis, placements: mandatory.map(({patientNumber, procedureId, startAt}) => ({patientNumber, procedureId, startAt}))}
}
