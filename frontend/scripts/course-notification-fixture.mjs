// Disposable fake backend for SSR and client reads/writes. Never connects to PostgreSQL.
import {createServer} from "node:http"
import {pathToFileURL} from "node:url"

export const courseDate = "2026-12-01"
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
  const settings = {timeStepMinutes: 10, displayStartHour: 8, displayEndHour: 18,
    workWeek: Array.from({length: 7}, (_, i) => ({weekday: i+1, open: i<5, start: "09:00", end: "16:00", breaks: []}))}
  const server = createServer(async (req, res) => {
    const path = new URL(req.url, "http://fixture").pathname
    const respond = (status, payload, headers = {}) => {
      res.writeHead(status, {"Content-Type": "application/json", ...headers})
      res.end(JSON.stringify(payload))
    }
    try {
      if (req.method === "GET") {
        if (path === "/v1/procedures") return respond(200, catalog, {ETag: `"${catalogRevision}"`})
        if (path === "/v1/day-plans") return respond(200, plan)
        if (path === "/v1/appointments" || path === "/v1/patient-absences") return respond(200, [])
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
