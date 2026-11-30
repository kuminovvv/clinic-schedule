// Disposable fake backend for SSR and client reads/writes. Never connects to PostgreSQL.
import {createServer} from "node:http"
import {pathToFileURL} from "node:url"

export const courseDate = "2026-12-01"
export const navigationCourseDate = "2026-11-30"
export const otherCourseDate = "2026-12-02"
export const absentCourseDate = "2026-12-03"
export const navigationDay = "2026-12-08"
const procedure = (id, name, isOptional) => ({
  id, name, isOptional, isRelaxing: false, durationMinutes: 30,
  preparationMinutes: 0, minIntervalDays: 1, defaultWeeklyCount: 5,
  defaultSessionCount: 2, room: id, defaultPrerequisiteId: "",
})

export const startCourseFixture = async (port = 0, host = "127.0.0.1") => {
  let catalog = [procedure("required", "Массаж", false), procedure("extra", "Ароматерапия", true),
    {...procedure("pool", "Бассейн", false), isRelaxing: true},
    {...procedure("bath", "Ванна", false), isRelaxing: true}]
  let catalogRevision = 1
  let plan = {date: courseDate, revision: 1, selectedPatientNumber: 1, plans: [{
    patientNumber: 1, severity: "medium", arrivalDate: courseDate, departureDate: "2026-12-10",
    stayDays: 10, procedureIds: ["required", "extra"], procedureCounts: {required: 2, extra: 2},
    procedurePrerequisites: {}, procedurePrerequisiteOverrides: {},
  }]}
  const navigationPlan = (date, numbers, procedureId) => ({date, revision: 1,
    selectedPatientNumber: numbers.at(-1), plans: numbers.map(patientNumber => ({
      ...plan.plans[0], patientNumber, arrivalDate: date, departureDate: "2026-12-18",
      stayDays: date === navigationCourseDate ? 19 : 17,
      procedureIds: [procedureId], procedureCounts: {[procedureId]: 2},
    }))})
  const navigationPlans = new Map([
    [navigationCourseDate, navigationPlan(navigationCourseDate, [1, 2, 3, 4], "required")],
    [otherCourseDate, navigationPlan(otherCourseDate, [1, 2], "pool")],
  ])
  const appointment = (id, hour, sourcePlanDate, patientNumber) => ({
    id, title: patientNumber ? `Пациент ${patientNumber} · Тест ${id}` : `Запись ${id}`, description: "", color: "blue",
    status: "scheduled", generatedByPlanner: Boolean(sourcePlanDate), patientNumber, sourcePlanDate,
    procedureId: sourcePlanDate === otherCourseDate ? "pool" : "required", room: id,
    startAt: `${navigationDay}T${hour}:00:00`, endAt: `${navigationDay}T${hour}:30:00`,
  })
  const appointments = [
    ...[1, 2, 3, 4].map(n => appointment(`same-${n}`, "09", navigationCourseDate, n)),
    appointment("mixed-a", "11", navigationCourseDate, 1),
    appointment("mixed-b", "11", navigationCourseDate, 2),
    appointment("mixed-c", "11", otherCourseDate, 1),
    appointment("mixed-d", "11", absentCourseDate, 1),
    ...[1, 2, 3, 4].map(n => appointment(`unlinked-${n}`, "13")),
  ]
  const settings = {timeStepMinutes: 10, displayStartHour: 8, displayEndHour: 18,
    workWeek: Array.from({length: 7}, (_, i) => ({weekday: i+1, open: i<5, start: "09:00", end: "16:00", breaks: []}))}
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
        if (path === "/v1/day-plans") {
          const date = url.searchParams.get("date")
          return respond(200, date === courseDate ? plan : navigationPlans.get(date) ?? {date, revision: 0, selectedPatientNumber: null, plans: []})
        }
        if (path === "/v1/appointments") return respond(200, appointments.filter(item =>
          item.startAt.slice(0, 10) >= (url.searchParams.get("from") ?? "") && item.startAt.slice(0, 10) < (url.searchParams.get("to") ?? "9999")))
        if (path === "/v1/patient-absences") return respond(200, [])
        if (path === "/v1/calendar-settings") return respond(200, settings)
      }
      if (req.method === "PUT") {
        const chunks = []
        for await (const chunk of req) chunks.push(chunk)
        const body = JSON.parse(Buffer.concat(chunks).toString())
        if (path === "/v1/procedures") {
          catalog = body
          return respond(200, catalog, {ETag: `"${++catalogRevision}"`})
        }
        if (path === "/v1/day-plans") {
          if (body.date !== courseDate) return respond(400, {error: "Unexpected navigation plan write"})
          plan = {...body, revision: plan.revision+1}
          return respond(200, plan)
        }
      }
      return respond(404, {error: "Unexpected fixture request: " + req.method + " " + path})
    } catch (err) {
      return respond(500, {error: String(err)})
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
