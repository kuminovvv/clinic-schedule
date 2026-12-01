// Disposable fake backend for SSR and client reads/writes. Never connects to PostgreSQL.
import {createServer} from "node:http"
import {pathToFileURL} from "node:url"

export const courseDate = "2026-12-01"
export const navigationCourseDate = "2026-11-30"
export const otherCourseDate = "2026-12-02"
export const absentCourseDate = "2026-12-03"
export const navigationDay = "2026-12-08"
export const draftCourseDate = "2027-01-04"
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
  const draftPlan = {date: draftCourseDate, revision: 1, selectedPatientNumber: 1, plans: [{
    patientNumber: 1, severity: "medium", arrivalDate: draftCourseDate, departureDate: "2027-01-15", stayDays: 12,
    procedureIds: ["required", "pool", "extra"], procedureCounts: {required: 3, pool: 1, extra: 1},
    procedurePrerequisites: {}, procedurePrerequisiteOverrides: {},
  }]}
  const draftAppointment = (id, procedureId, startAt, optional = false) => {
    const p = catalog.find(item => item.id === procedureId)
    const end = new Date(startAt + ":00Z")
    end.setUTCMinutes(end.getUTCMinutes() + 30)
    return {id, title: `Пациент 1 · ${p.name}`, description: "30 мин + 0 мин подготовка", color: p.isRelaxing ? "teal" : "blue",
      status: "scheduled", generatedByPlanner: true, patientNumber: 1, procedureId, room: p.room,
      sourcePlanDate: draftCourseDate, startAt, endAt: end.toISOString().slice(0,16), optional}
  }
  const fixed = {...draftAppointment("draft-fixed", "required", draftCourseDate+"T09:00"), manuallyModified:true}
  const initialGraph = () => [
    draftAppointment("draft-pool", "pool", draftCourseDate+"T11:00"),
    draftAppointment("draft-required", "required", "2027-01-05T10:00"),
  ]
  appointments.push(fixed, draftAppointment("old-auto", "required", "2027-01-06T09:00"))
  for (let n=2;n<=5;n++) {
    appointments.push({...draftAppointment("external-"+n, "pool", draftCourseDate+"T09:00"),
      patientNumber:n, title:`Внешний пациент ${n}`, sourcePlanDate:"2027-01-01", room:"external-"+n})
  }
  let draft = null, publishedReport = null, nextId = 0
  const basis = "a".repeat(64)
  const draftResult = (graph, status = "manual_incomplete") => {
    const mandatory = graph.filter(item => !item.optional)
    const details = ["required","pool"].flatMap(id => {
      const requestedCount = draftPlan.plans[0].procedureCounts[id]
      const scheduledCount = mandatory.filter(item => item.procedureId === id).length + (id === "required" ? 1 : 0)
      const missingCount = requestedCount - scheduledCount
      return missingCount > 0 ? [{patientNumber:1, procedureId:id, procedureName:catalog.find(p=>p.id===id).name,requestedCount,scheduledCount,missingCount}] : []
    })
    const unscheduledCount = details.reduce((sum,item)=>sum+item.missingCount,0)
    const optionalScheduledCount = unscheduledCount ? 0 : 1
    return {appointments:[...mandatory,...(optionalScheduledCount ? [draftAppointment("draft-extra", "extra", draftCourseDate+"T10:00",true)] : [])],
      scheduledCount:4-unscheduledCount, unscheduledCount, unscheduledDetails:details,
      searchStatus:unscheduledCount ? status : "complete", warnings:[], optionalRequestedCount:1,
      optionalScheduledCount, optionalSkippedCount:1-optionalScheduledCount}
  }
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
          if (date === draftCourseDate) return respond(200, draftPlan)
          return respond(200, date === courseDate ? plan : navigationPlans.get(date) ?? {date, revision: 0, selectedPatientNumber: null, plans: []})
        }
        if (path === "/v1/appointments") return respond(200, appointments.filter(item =>
          item.startAt.slice(0, 10) >= (url.searchParams.get("from") ?? "") && item.startAt.slice(0, 10) < (url.searchParams.get("to") ?? "9999")))
        if (path === "/v1/patient-absences") return respond(200, [])
        if (path === "/v1/calendar-settings") return respond(200, settings)
        if (path === "/v1/schedule-drafts") {
          if (!url.searchParams.has("date")) return respond(200, draft ? [{date:draft.date,scheduledCount:draft.result.scheduledCount,unscheduledCount:draft.result.unscheduledCount}] : [])
          if (draft && url.searchParams.get("date") === draft.date) return respond(200, draft)
          return respond(404, {error:"schedule draft not found"})
        }
        if (path === "/v1/schedule-reports/incomplete") return respond(200, publishedReport?.unscheduledCount ? [publishedReport] : [])
      }
      if (path === "/v1/schedules/generate" || path.startsWith("/v1/schedule-drafts")) {
        const chunks = []
        for await (const chunk of req) chunks.push(chunk)
        const body = JSON.parse(Buffer.concat(chunks).toString())
        if (body.date !== draftCourseDate) return respond(400,{error:"Unexpected fixture draft date"})
        if (path === "/v1/schedules/generate" && body.preview) {
          return respond(200,{...draftResult(initialGraph(),"search_exhausted"),draftBasis:basis,draftProtected:{mandatory:1,optional:0}})
        }
        if (path === "/v1/schedules/generate" && body.draft) {
          if (draft) return respond(409,{error:"schedule draft already exists"})
          if (body.draft.basis !== basis) return respond(409,{error:"schedule draft basis changed; retry preview"})
          const graph = body.draft.placements.map(item => draftAppointment("draft-"+(++nextId),item.procedureId,item.startAt))
          draft = {date:draftCourseDate,id:"draft-id-"+(++nextId),revision:1,stale:false,protectedIds:[fixed.id],result:draftResult(graph,"search_exhausted")}
          return respond(201,draft)
        }
        if (!draft || body.id !== draft.id || body.revision !== draft.revision) return respond(409,{error:"schedule draft changed concurrently"})
        if (path === "/v1/schedule-drafts/edit") {
          if (body.startAt?.slice(11,16) === "03:00") return respond(422,{error:"patient 1: appointment is outside organization hours or overlaps a closure"})
          let graph = draft.result.appointments.filter(item => !item.optional)
          if (body.action === "place") graph.push(draftAppointment("draft-"+(++nextId),body.procedureId,body.startAt))
          else {
            const item = graph.find(a=>a.id===body.appointmentId)
            if (!item) return respond(422,{error:"draft appointment is not editable"})
            graph = graph.filter(a=>a.id!==item.id)
            if (body.action === "move") graph.push(draftAppointment(item.id,item.procedureId,body.startAt))
          }
          draft = {...draft,revision:draft.revision+1,result:draftResult(graph)}
          return respond(200,draft)
        }
        if (path === "/v1/schedule-drafts/publish") {
          if (draft.result.unscheduledCount && !body.confirmIncomplete) return respond(409,{error:"incomplete draft requires explicit confirmation"})
          const result = draft.result
          for(let index=appointments.length-1;index>=0;index--) {
            if(appointments[index].sourcePlanDate===draftCourseDate && appointments[index].id!==fixed.id) appointments.splice(index,1)
          }
          appointments.push(...result.appointments)
          publishedReport={date:draftCourseDate,scheduledCount:result.scheduledCount,unscheduledCount:result.unscheduledCount}
          draft=null
          return respond(200,result)
        }
        if (path === "/v1/schedule-drafts" && req.method === "DELETE") {
          draft=null
          res.writeHead(204)
          return res.end()
        }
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
          if (body.date === draftCourseDate) return respond(200,draftPlan)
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
