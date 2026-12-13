import assert from "node:assert/strict"
import {chromium} from "playwright"

const base = process.env.COURSE_IDENTITY_BASE_URL ?? "http://127.0.0.1:3001"
const api = async path => {
  const response = await fetch(`${base}/api/backend${path}`)
  const payload = await response.json()
  assert.ok(response.ok,`GET ${path} failed: ${response.status} ${JSON.stringify(payload)}`)
  return payload
}

const active = await api("/v1/day-plans/active")
const reloaded = await api("/v1/day-plans/active")
assert.ok(active.planId,"The active workspace must have a stable UUID")
assert.equal(reloaded.planId,active.planId,"Reload must not select a different workspace")
assert.ok(Array.isArray(active.plans))
const courseIds = active.plans.map(patient=>patient.courseId)
assert.ok(courseIds.every(Boolean),"Every patient course must have its own UUID")
assert.equal(new Set(courseIds).size,courseIds.length,"Course UUIDs must be unique within the active workspace")
assert.ok(active.plans.some(patient=>patient.arrivalDate!==active.date),"Treatment dates must be independent of the workspace's internal compatibility date")

const index = await api("/v1/day-plans/index")
const courses = await api("/v1/day-plans/courses")
assert.equal(index.length,1,"The user-facing plan index must expose one active workspace")
assert.equal(index[0].planId,active.planId)
assert.ok(courses.every(course=>course.planId===active.planId),"Calendar course options must come only from the active workspace")
assert.deepEqual(new Set(courses.map(course=>course.courseId)),new Set(courseIds))

const browser = await chromium.launch({headless:true})
const page = await browser.newPage({viewport:{width:1440,height:900}})
const errors = []
page.on("pageerror",error=>errors.push(error.message))
try {
  await page.goto(`${base}/schedule/patients?date=2099-01-01&planId=00000000-0000-0000-0000-000000000000`)
  await page.waitForURL(url=>url.pathname==="/schedule/patients"&&!url.searchParams.has("date")&&!url.searchParams.has("planId"))
  await page.getByRole("heading",{name:"Курсы процедур"}).waitFor()
  await page.getByText("Рабочий план",{exact:true}).waitFor()
  assert.equal(await page.getByRole("button",{name:"Все планы лечения"}).count(),0)
  assert.equal(await page.getByText("Дата плана",{exact:true}).count(),0)
  await page.reload()
  await page.getByText("Рабочий план",{exact:true}).waitFor()
  assert.deepEqual(errors,[])
  console.log("PASS: one stable active workspace UUID, UUID-based patient courses, date-independent treatment ranges, no plan/date selector")
} finally {
  await page.close()
  await browser.close()
}
