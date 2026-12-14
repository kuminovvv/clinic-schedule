// Disposable fake backend for SSR and client reads/writes. Never connects to PostgreSQL.
import {createServer} from "node:http"
import {pathToFileURL} from "node:url"

export const courseDate = "2026-12-01"
export const navigationCourseDate = courseDate
export const otherCourseDate = "2026-12-02"
export const absentCourseDate = "2026-12-03"
export const navigationDay = "2026-12-08"
export const mainPlanId = "11111111-1111-4111-8111-111111111111"
export const navigationPlanId = mainPlanId
export const otherPlanId = "33333333-3333-4333-8333-333333333333"
export const mainCourseId = "11111111-0000-4000-8000-000000000001"
export const navigationPatientOneCourseId = mainCourseId
export const navigationPatientThreeCourseId = "11111111-0000-4000-8000-000000000003"
export const otherPatientOneCourseId = "33333333-0000-4000-8000-000000000001"

const courseIdFor = (planId, patientNumber) => `${planId.slice(0, 8)}-0000-4000-8000-${String(patientNumber).padStart(12, "0")}`
const procedure = (id, name, isOptional) => ({
  id, name, isOptional, isRelaxing: false, durationMinutes: 30,
  preparationMinutes: 0, minIntervalDays: 1, defaultWeeklyCount: 5,
  defaultSessionCount: 2, room: id, defaultPrerequisiteId: "",
})

const makePlan = ({planId, name, date, patientNumbers, procedureId, procedureIds = [procedureId], procedureCounts = {[procedureId]: 2}, arrivalDate = date, departureDate = "2026-12-18", stayDays = 17}) => ({
  planId, name, date, createdAt: `${date}T10:00:00+06:00`, revision: 1,
  selectedPatientNumber: patientNumbers.at(-1),
  plans: patientNumbers.map((patientNumber) => ({
    courseId: courseIdFor(planId, patientNumber),
    patientNumber, severity: "medium", arrivalDate, departureDate, stayDays,
    procedureIds: [...procedureIds], procedureCounts: {...procedureCounts},
    procedurePrerequisites: {}, procedurePrerequisiteOverrides: {}, procedurePrerequisiteAlternatives: {},
  })),
})

export const startCourseFixture = async (port = 0, host = "127.0.0.1") => {
  let catalog = [procedure("required", "Массаж", false), procedure("extra", "Ароматерапия", true),
    {...procedure("pool", "Бассейн", false), isRelaxing: true},
    {...procedure("bath", "Ванна", false), isRelaxing: true}]
  let catalogRevision = 1
  let nextPlanNumber = 4
  let nextAppointmentNumber = 1
  let mainPlan = makePlan({
    planId: mainPlanId, name: "Рабочий план", date: courseDate, patientNumbers: [1, 2, 3, 4],
    procedureIds: ["required", "extra"], procedureCounts: {required: 2, extra: 2},
    departureDate: "2026-12-10", stayDays: 10,
  })
  mainPlan.selectedPatientNumber = 1
  const poolPatient = mainPlan.plans.find(patient => patient.patientNumber === 2)
  poolPatient.procedureIds = ["pool"]
  poolPatient.procedureCounts = {pool: 2}
  poolPatient.arrivalDate = "2026-12-02"
  poolPatient.departureDate = "2026-12-18"
  poolPatient.stayDays = 17
  const thirdPatient = mainPlan.plans.find(patient => patient.patientNumber === 3)
  thirdPatient.arrivalDate = "2026-12-03"
  thirdPatient.departureDate = "2026-12-18"
  thirdPatient.stayDays = 16
  const fourthPatient = mainPlan.plans.find(patient => patient.patientNumber === 4)
  fourthPatient.arrivalDate = "2026-12-04"
  fourthPatient.departureDate = "2026-12-18"
  fourthPatient.stayDays = 15
  const otherPlan = makePlan({planId: otherPlanId, name: "Другой план", date: otherCourseDate, patientNumbers: [1, 2], procedureId: "pool", departureDate: "2026-12-18", stayDays: 17})
  const plans = new Map([[mainPlanId, mainPlan], [otherPlanId, otherPlan]])

  const courseFor = (plan, patientNumber) => plan.plans.find((patient) => patient.patientNumber === patientNumber)
  const allCourses = () => mainPlan.plans.map((patient) => ({
    planId: mainPlan.planId, courseId: patient.courseId, planDate: mainPlan.date, planName: mainPlan.name,
    patientNumber: patient.patientNumber, arrivalDate: patient.arrivalDate, departureDate: patient.departureDate,
    severity: patient.severity, stayDays: patient.stayDays,
  }))
  const allIndexItems = () => [mainPlan].map((plan) => ({
    planId: plan.planId, name: plan.name, date: plan.date, createdAt: plan.createdAt,
    patientNumbers: plan.plans.map((patient) => patient.patientNumber),
    arrivalDate: plan.plans.map((patient) => patient.arrivalDate).sort()[0] ?? "",
    departureDate: plan.plans.map((patient) => patient.departureDate).sort().at(-1) ?? "",
    scheduledCount: appointments.filter((item) => item.sourcePlanId === plan.planId && item.status === "scheduled").length,
  }))
  const appointment = (id, hour, sourcePlan, patientNumber) => {
    const patient = sourcePlan ? courseFor(sourcePlan, patientNumber) : undefined
    return {
      id, title: patientNumber ? `Пациент ${patientNumber} · Тест ${id}` : `Запись ${id}`, description: "", color: "blue",
      status: "scheduled", generatedByPlanner: Boolean(sourcePlan), manuallyModified: false, patientNumber,
      sourcePlanDate: sourcePlan?.date, sourcePlanId: patient ? sourcePlan.planId : undefined,
      sourceCourseId: patient?.courseId, procedureId: patient?.procedureIds?.[0] ?? "required", room: id,
      startAt: `${navigationDay}T${hour}:00:00`, endAt: `${navigationDay}T${hour}:30:00`,
    }
  }
  let appointments = [
    ...[1, 2, 3, 4].map((number) => appointment(`same-${number}`, "09", mainPlan, number)),
    appointment("mixed-a", "11", mainPlan, 1),
    appointment("mixed-b", "11", mainPlan, 2),
    appointment("mixed-c", "11", mainPlan, 3),
    appointment("mixed-d", "11", undefined, 4),
    appointment("unlinked-1", "13", undefined, undefined), ...[2, 3, 4].map((number) => appointment(`unlinked-${number}`, "13", undefined, number)),
  ]
  appointments.find((item) => item.id === "mixed-d").sourcePlanDate = absentCourseDate

  const settings = {timeStepMinutes: 10, displayStartHour: 8, displayEndHour: 18,
    workWeek: Array.from({length: 7}, (_, index) => ({weekday: index + 1, open: index < 5, start: "09:00", end: "16:00", breaks: []}))}
  const readBody = async (req) => {
    const chunks = []
    for await (const chunk of req) chunks.push(chunk)
    return chunks.length ? JSON.parse(Buffer.concat(chunks).toString()) : {}
  }
  const server = createServer(async (req, res) => {
    const url = new URL(req.url, "http://fixture")
    const path = url.pathname
    const respond = (status, payload, headers = {}) => {
      res.writeHead(status, {"Content-Type": "application/json", ...headers})
      res.end(JSON.stringify(payload))
    }
    try {
      if (req.method === "GET") {
        if (path === "/v1/procedures") return respond(200, catalog, {ETag: `"${catalogRevision}"`})
        if (path === "/v1/day-plans/index") return respond(200, allIndexItems())
        if (path === "/v1/day-plans/courses") return respond(200, allCourses())
        if (path === "/v1/day-plans/active") return respond(200, mainPlan)
        if (path === "/v1/day-plans") {
          const date = url.searchParams.get("date") ?? ""
          const matches = [...plans.values()].filter((plan) => plan.date === date)
          if (matches.length > 1) return respond(409, {error: "multiple plans match this date"})
          return respond(200, matches[0] ?? {date, revision: 0, selectedPatientNumber: null, plans: []})
        }
        if (path.startsWith("/v1/day-plans/")) {
          const plan = plans.get(decodeURIComponent(path.slice("/v1/day-plans/".length)))
          return plan ? respond(200, plan) : respond(404, {error: "treatment plan was not found"})
        }
        if (path === "/v1/appointments") return respond(200, appointments.filter((item) =>
          item.startAt.slice(0, 10) >= (url.searchParams.get("from") ?? "") && item.startAt.slice(0, 10) < (url.searchParams.get("to") ?? "9999")))
        if (path === "/v1/patient-absences") return respond(200, [])
        if (path === "/v1/calendar-settings") return respond(200, settings)
        if (path === "/v1/schedule-report") return respond(200, {planId: url.searchParams.get("planId") ?? "", date: url.searchParams.get("date") ?? "", scheduledCount: 0, unscheduledCount: 0, unscheduledPatientNumbers: []})
      }
      if (req.method === "POST") {
        const body = await readBody(req)
        if (path === "/v1/day-plans") {
          const id = `44444444-4444-4444-8444-${String(nextPlanNumber++).padStart(12, "0")}`
          const created = {planId: id, name: body.name, date: body.date, createdAt: new Date().toISOString(), revision: 1, selectedPatientNumber: null, plans: []}
          plans.set(id, created)
          return respond(201, created)
        }
        if (path === "/v1/course-sessions") {
          const plan = plans.get(body.planId)
          const patient = plan && plan.plans.find((item) => item.courseId === body.courseId && item.patientNumber === body.patientNumber)
          if (!patient) return respond(404, {error: "patient course was not found"})
          patient.procedureIds = [...new Set([...patient.procedureIds, body.procedureId])]
          patient.procedureCounts[body.procedureId] = (patient.procedureCounts[body.procedureId] ?? 0) + 1
          plan.revision += 1
          const saved = {
            id: `course-session-${nextAppointmentNumber++}`, ...body, sourcePlanId: plan.planId,
            sourceCourseId: patient.courseId, sourcePlanDate: plan.date, status: "scheduled",
            generatedByPlanner: true, manuallyModified: true, patientNumber: patient.patientNumber,
          }
          appointments.push(saved)
          return respond(201, saved)
        }
        if (path === "/v1/schedules/generate" || path === "/v1/schedules/supplement") {
          const operation = path.endsWith("/supplement") ? "supplement" : "replace"
          const generated = appointments.filter((item) => item.sourcePlanId === body.planId && item.status === "scheduled")
          const result = {operation, snapshotToken: "fixture-snapshot-token", searchStatus: "complete", scheduledCount: generated.length,
            unscheduledCount: 0, warnings: [], addedCount: 0, preservedCount: generated.length, removedCount: 0,
            appointments: [], preservedAppointments: generated, removedAppointments: [], unscheduledPatientNumbers: [],
            selectableAppointments: [], preserveAppointmentIds: [],
            optionalRequestedCount: 0, optionalScheduledCount: 0, optionalSkippedCount: 0}
          return respond(200, result)
        }
      }
      if (req.method === "PUT") {
        const body = await readBody(req)
        if (path === "/v1/procedures") {
          catalog = body
          return respond(200, catalog, {ETag: `"${++catalogRevision}"`})
        }
        if (path === "/v1/day-plans/active") {
          const updated = {...body, planId: mainPlan.planId, name: mainPlan.name, date: mainPlan.date, revision: mainPlan.revision + 1}
          mainPlan = updated
          plans.set(mainPlanId, updated)
          return respond(200, updated)
        }
        if (path.startsWith("/v1/day-plans/")) {
          const id = decodeURIComponent(path.slice("/v1/day-plans/".length))
          const current = plans.get(id)
          if (!current) return respond(404, {error: "treatment plan was not found"})
          const updated = {...body, planId: id, revision: current.revision + 1}
          plans.set(id, updated)
          if (id === mainPlanId) mainPlan = updated
          return respond(200, updated)
        }
        if (path === "/v1/day-plans") {
          const matches = [...plans.values()].filter((plan) => plan.date === body.date)
          if (matches.length !== 1) return respond(409, {error: "planId is required when the date is ambiguous"})
          const updated = {...body, planId: matches[0].planId, revision: matches[0].revision + 1}
          plans.set(updated.planId, updated)
          if (updated.planId === mainPlanId) mainPlan = updated
          return respond(200, updated)
        }
        if (path.startsWith("/v1/appointments/")) {
          const id = decodeURIComponent(path.slice("/v1/appointments/".length))
          const index = appointments.findIndex((item) => item.id === id)
          if (index < 0) return respond(404, {error: "appointment was not found"})
          appointments[index] = {...body, id}
          return respond(200, appointments[index])
        }
      }
      if (req.method === "DELETE" && path.startsWith("/v1/appointments/")) {
        const id = decodeURIComponent(path.slice("/v1/appointments/".length))
        const item = appointments.find((appointment) => appointment.id === id)
        if (!item) return respond(404, {error: "appointment was not found"})
        item.status = "cancelled"
        item.manuallyModified = true
        return respond(200, item)
      }
      return respond(404, {error: "Unexpected fixture request: " + req.method + " " + path})
    } catch (error) {
      return respond(500, {error: String(error)})
    }
  })
  await new Promise((resolve, reject) => {
    server.once("error", reject)
    server.listen(port, host, resolve)
  })
  return server
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await startCourseFixture(18080, "127.0.0.1")
}
