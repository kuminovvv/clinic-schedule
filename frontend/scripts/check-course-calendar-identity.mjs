import assert from "node:assert/strict"
import {chromium} from "playwright"

const base = process.env.COURSE_IDENTITY_BASE_URL ?? "http://127.0.0.1:3001"
const date = process.env.COURSE_IDENTITY_SMOKE_DATE ?? "2099-01-01"
const appointmentId = "smoke-legacy-plan-only-b"
const api = async path => {
  const response = await fetch(`${base}/api/backend${path}`)
  const payload = await response.json()
  assert.ok(response.ok,`GET ${path} failed: ${response.status}`)
  return payload
}

const nextDate = new Date(`${date}T00:00:00Z`)
nextDate.setUTCDate(nextDate.getUTCDate()+1)
const to = nextDate.toISOString().slice(0,10)
const appointments = await api(`/v1/appointments?from=${date}&to=${to}`)
const source = appointments.find(item=>item.id===appointmentId)
const otherCourse = appointments.find(item=>item.id==="smoke-course-a")
assert.ok(source,"Legacy appointment fixture is missing")
assert.ok(source.sourcePlanId && !source.sourceCourseId,"The target must have a plan UUID but no course UUID")
assert.ok(otherCourse?.sourceCourseId,"The overlapping appointment must have a course UUID")
assert.notEqual(source.sourcePlanId,otherCourse.sourcePlanId,"Fixtures must belong to different plans")
assert.equal(source.patientNumber,otherCourse.patientNumber,"Fixtures must reuse the same patient number")
assert.notEqual(source.room,otherCourse.room,"Different plans must not be blocked by the same room")

const browser = await chromium.launch({headless:true})
const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
const errors = []
page.on("pageerror",error=>errors.push(error.message))
page.on("console",message=>{if(message.type()==="error") errors.push(message.text())})

try {
  await page.goto(`${base}/?date=${date}`)
  const card = page.locator("[data-appointment-card]").filter({hasText:"SMOKE LEGACY PLAN-ONLY B"})
  await card.waitFor()
  await card.click()

  const editor = page.getByRole("dialog")
  await editor.getByRole("button",{name:"Подобрать время переноса"}).click()
  const dialog = page.getByTestId("availability-dialog")
  await dialog.waitFor()
  await page.locator("#availability-not-before").fill("10:00")

  const candidate = dialog.locator('[data-testid="availability-candidate"]').filter({hasText:"10:00–10:40"}).first()
  await candidate.waitFor()
  const label = await candidate.getAttribute("aria-label")
  assert.ok(label?.includes("Smoke Room B"),`Unexpected availability candidate: ${label}`)
  assert.deepEqual(errors,[])
  console.log("PASS: legacy plan-only appointment can select a slot occupied at the same time by the same patient in a different UUID course")
} finally {
  await page.close()
  await browser.close()
}
