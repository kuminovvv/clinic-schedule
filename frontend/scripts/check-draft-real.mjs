// Real browser/API/PostgreSQL lifecycle. Starts its own disposable network and
// containers; never accepts a URL for an existing clinic installation.
import assert from "node:assert/strict"
import {randomUUID} from "node:crypto"
import {execFileSync} from "node:child_process"
import {setTimeout as delay} from "node:timers/promises"
import {chromium} from "playwright"

const name = "clinic-draft-e2e-" + randomUUID().slice(0,8)
const db = name+"-db", api = name+"-api", web = name+"-web"
const docker = (...args) => execFileSync("docker",args,{encoding:"utf8"}).trim()
const containers = []
let network = false, browser
const launch = (container,...args) => {
  docker("run","--rm","-d","--name",container,"--network",name,...args)
  containers.push(container)
}
const url = (container, port) => "http://"+docker("port",container,port+"/tcp").split("\n")[0]
const wait = async (check) => {
  for(let i=0;i<60;i++) {
    try {if(await check()) return} catch { /* isolated service is starting */ }
    await delay(500)
  }
  throw new Error("Isolated test service failed to start")
}
const date="2099-01-05"
const procedure=(id,name,room,isOptional=false)=>({id,name,room,isOptional,isRelaxing:false,durationMinutes:30,
  preparationMinutes:0,minIntervalDays:1,defaultWeeklyCount:7,defaultSessionCount:1})
const catalog=[procedure("e2e-a","Массаж","a"),procedure("e2e-b","ЛФК","b"),procedure("e2e-c","Ванна","c"),procedure("e2e-extra","Ароматерапия","extra",true)]

try {
  docker("network","create",name)
  network=true
  launch(db,"--network-alias","db","-e","POSTGRES_DB=clinic_test","-e","POSTGRES_USER=clinic_test","-e","POSTGRES_PASSWORD=test_only_password","postgres:17-alpine")
  await wait(()=>{docker("exec",db,"pg_isready","-h","127.0.0.1","-U","clinic_test","-d","clinic_test");return true})
  launch(api,"--network-alias","backend","-p","127.0.0.1::8080","-e","LISTEN_ADDR=0.0.0.0:8080","-e","CLINIC_TIMEZONE=Asia/Omsk","-e","CLINIC_COURSE_OPTIMIZER=fast",
    "-e","DATABASE_URL=postgres://clinic_test:test_only_password@db:5432/clinic_test?sslmode=disable",
    process.env.CLINIC_TEST_BACKEND_IMAGE ?? "clinic-schedule-sched04-backend:local")
  const backend=url(api,8080)
  await wait(async()=> (await fetch(backend+"/healthz")).status===204)
  launch(web,"-p","127.0.0.1::3000","-e","BACKEND_INTERNAL_URL=http://backend:8080","-e","CLINIC_TIMEZONE=Asia/Omsk",
    process.env.CLINIC_TEST_FRONTEND_IMAGE ?? "clinic-schedule-sched04-frontend:local")
  const base=url(web,3000)
  await wait(async()=>{const res=await fetch(base+"/?date="+date);await res.text();return res.ok})
  const request = async (method,path,body,status=200,headers={}) => {
    const response=await fetch(backend+path,{method,headers:{...(body===undefined?{}:{"Content-Type":"application/json"}),...headers},body:body===undefined?undefined:JSON.stringify(body)})
    const raw=await response.text()
    assert.equal(response.status,status,`${method} ${path}: ${raw}`)
    return {data:raw?JSON.parse(raw):null,etag:response.headers.get("etag")}
  }
  const saveCatalog=async items=>{
    const current=await request("GET","/v1/procedures")
    return request("PUT","/v1/procedures",items,200,{"If-Match":current.etag})
  }
  const getPublished=async()=> (await request("GET","/v1/appointments?from="+date+"&to=2099-01-06")).data.filter(item=>item.sourcePlanDate===date).sort((a,b)=>a.id.localeCompare(b.id))
  const getDraft=async()=> (await request("GET","/v1/schedule-drafts?date="+date)).data
  await saveCatalog(catalog)
  await request("PUT","/v1/day-plans",{date,revision:0,selectedPatientNumber:1,plans:[{patientNumber:1,severity:"medium",arrivalDate:date,departureDate:date,stayDays:1,
    procedureIds:catalog.map(item=>item.id),procedureCounts:Object.fromEntries(catalog.map(item=>[item.id,1])),procedurePrerequisites:{},procedurePrerequisiteOverrides:{}}]})
  const original=await request("POST","/v1/schedules/generate",{date})
  assert.equal(original.data.unscheduledCount,0)
  const before=await getPublished()
  assert.equal(before.filter(item=>!item.optional).length,3)
  // Block a newly assigned room, without modifying any previously published
  // bookings. Generation must leave the old full graph intact until publish.
  await saveCatalog(catalog.map(item=>item.id==="e2e-c"?{...item,room:"blocked"}:item))
  for(const [id,startAt,endAt] of [["block-am","09:00","13:00"],["block-pm","14:00","16:00"]]) {
    await request("PUT","/v1/appointments/"+id,{title:"Test room block",startAt:date+"T"+startAt,endAt:date+"T"+endAt,description:"",color:"blue",status:"scheduled",patientNumber:999,room:"blocked"})
  }
  browser=await chromium.launch({headless:true,...(process.env.PLAYWRIGHT_CHANNEL?{channel:process.env.PLAYWRIGHT_CHANNEL}:{})})
  const page=await browser.newPage({viewport:{width:1440,height:900}})
  const errors=[], ordinaryWrites=[]
  page.on("pageerror",error=>errors.push(error.message))
  page.on("request",req=>{if(req.method()!=="GET"&&req.url().includes("/api/backend/v1/appointments"))ordinaryWrites.push(req.url())})
  const ready=async count=>{
    await page.getByRole("heading",{name:"Осталось разместить · "+count,exact:true}).waitFor()
    await page.waitForFunction(()=>!Array.from(document.querySelectorAll("button")).find(el=>el.textContent==="Сохранить расписание")?.disabled)
  }
  await page.goto(base+"/schedule/patients?date="+date)
  await page.getByRole("button",{name:"Составить курс процедур",exact:true}).click()
  const notice=page.locator('[data-slot="toast"][data-type="constraint"]')
  await notice.waitFor()
  await notice.locator('button[aria-label="Закрыть уведомление"]').click()
  await page.getByRole("button",{name:/Проверить предупреждения/}).click()
  await page.getByRole("button",{name:"Редактировать расписание вручную",exact:true}).click()
  await page.waitForURL(u=>u.pathname==="/schedule/draft")
  await ready(1)
  let draft=await getDraft()
  assert.equal(draft.result.scheduledCount,2)
  assert.deepEqual(await getPublished(),before)
  await page.getByRole("button",{name:"Выбрать время",exact:true}).click()
  let dialog=page.getByRole("dialog",{name:"Разместить обязательный сеанс"})
  await dialog.getByLabel("Время начала сеанса").fill("14:30")
  await dialog.getByRole("button",{name:"Разместить",exact:true}).click()
  await page.getByText("Кабинет занят",{exact:true}).waitFor()
  await dialog.getByRole("button",{name:"Отмена",exact:true}).click()
  assert.equal((await getDraft()).revision,draft.revision)
  // Move an existing mandatory session using precise local time.
  const movable=draft.result.appointments[0]
  await page.locator("[data-appointment-card]").filter({hasText:movable.title.split(" · ")[1]}).first().click()
  dialog=page.getByRole("dialog",{name:"Перенести сеанс"})
  await dialog.getByLabel("Время начала сеанса").fill("11:30")
  await dialog.getByRole("button",{name:"Перенести",exact:true}).click()
  await dialog.waitFor({state:"hidden"})
  await ready(1)
  draft=await getDraft()
  assert.equal(draft.result.appointments.find(item=>item.id===movable.id).startAt,date+"T11:30")
  assert.deepEqual(await getPublished(),before)
  await page.reload()
  await ready(1)
  assert.equal((await getDraft()).revision,draft.revision)
  await page.getByRole("button",{name:"Сохранить расписание",exact:true}).click()
  dialog=page.getByRole("dialog",{name:"Сохранить неполное расписание?"})
  await dialog.getByRole("button",{name:"Вернуться",exact:true}).click()
  assert.deepEqual(await getPublished(),before)
  await page.getByRole("button",{name:"Сохранить расписание",exact:true}).click()
  await dialog.getByRole("button",{name:"Подтвердить неполное сохранение",exact:true}).click()
  await page.waitForURL(u=>u.pathname==="/")
  await page.getByText("Сохранённое неполное расписание · 1",{exact:true}).waitFor()
  const partial=await getPublished()
  assert.equal(partial.filter(item=>!item.optional).length,2)
  assert.ok(partial.find(item=>item.id===movable.id&&item.manuallyModified))
  await request("GET","/v1/schedule-drafts?date="+date,undefined,404)
  // Restore external capacity and deliberately seed a valid partial draft
  // from the real preview, to exercise completion with the server optimizer.
  for(const id of ["block-am","block-pm"]) await request("DELETE","/v1/appointments/"+id,undefined,204)
  const preview=(await request("POST","/v1/schedules/generate",{date,preview:true})).data
  assert.equal(preview.unscheduledCount,0)
  const mandatory=preview.appointments.filter(item=>!item.optional)
  const omitted=mandatory.pop()
  assert.ok(omitted)
  const seed={basis:preview.draftBasis,placements:mandatory.map(({patientNumber,procedureId,startAt})=>({patientNumber,procedureId,startAt}))}
  draft=(await request("POST","/v1/schedules/generate",{date,draft:seed},201)).data
  assert.equal(draft.result.unscheduledCount,1)
  await page.reload()
  await page.getByRole("link",{name:"Продолжить редактирование черновика",exact:true}).click()
  await page.waitForURL(u=>u.pathname==="/schedule/draft")
  await ready(1)
  await page.getByRole("button",{name:"Выбрать время",exact:true}).click()
  dialog=page.getByRole("dialog",{name:"Разместить обязательный сеанс"})
  await dialog.getByLabel("Дата сеанса").fill(omitted.startAt.slice(0,10))
  await dialog.getByLabel("Время начала сеанса").fill(omitted.startAt.slice(11,16))
  await dialog.getByRole("button",{name:"Разместить",exact:true}).click()
  await dialog.waitFor({state:"hidden"})
  await ready(0)
  const complete=await getDraft()
  assert.equal(complete.result.scheduledCount,3)
  assert.equal(complete.result.optionalScheduledCount+complete.result.optionalSkippedCount,1)
  assert.deepEqual(await getPublished(),partial)
  await page.getByRole("button",{name:"Сохранить расписание",exact:true}).click()
  await page.getByRole("dialog",{name:"Сохранить расписание?",exact:true}).getByRole("button",{name:"Подтвердить сохранение",exact:true}).click()
  await page.waitForURL(u=>u.pathname==="/")
  await page.getByText("Сохранённое неполное расписание · 1",{exact:true}).waitFor({state:"hidden"})
  assert.equal((await getPublished()).filter(item=>!item.optional).length,3)
  assert.deepEqual((await request("GET","/v1/schedule-reports/incomplete")).data,[])
  assert.deepEqual(ordinaryWrites,[])
  assert.deepEqual(errors,[])
  console.log("PASS: real frontend + backend + disposable PostgreSQL: partial preview, invalid room, move/autosave/reload, explicit incomplete publication, resume, complete publication and report removal")
} finally {
  if(browser) await browser.close()
  for(const container of containers.reverse()) {
    try {docker("stop",container)} catch(error) {console.error("Test container cleanup:",container,error.message)}
  }
  if(network) docker("network","rm",name)
}
