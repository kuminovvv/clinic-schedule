import assert from "node:assert/strict"
import {navigationCourseDate, otherCourseDate, absentCourseDate, navigationDay} from "./course-notification-fixture.mjs"

export const verifyCalendarCourseLink = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}, timezoneId: "Asia/Omsk"})
  const writes = []
  const errors = []
  page.on("pageerror", error => errors.push({url: page.url(), message: error.message}))
  page.on("request", request => {
    if (request.url().includes("/api/backend/") && !["GET", "HEAD"].includes(request.method())) writes.push(request.method())
  })
  const calendar = `/?date=${navigationDay}`
  const openCluster = async (time) => {
    const [start, end] = time.split("–")
    await page.getByRole("button", {name: new RegExp(`с ${start} по ${end}\\.`)}).click({timeout: 10000})
    return page.getByRole("dialog", {name: "Сеансы в группе"})
  }
  const expectCourse = async (date, patient, count, procedure) => {
    await page.waitForURL(url => url.pathname === "/schedule/patients" && url.searchParams.get("date") === date && url.searchParams.get("patient") === patient, {timeout: 10000})
    const list = page.getByRole("complementary", {name: "Список пациентов"})
    await list.getByText(`${count} в списке`, {exact: true}).waitFor()
    if (procedure) {
      const field = page.getByRole("spinbutton", {name: `Количество сеансов: ${procedure}`})
      await field.waitFor()
      assert.equal(await field.inputValue(), "2")
    }
  }
  try {
    await page.goto(base + calendar)
    const first = await openCluster("09:00–09:30")
    await first.getByRole("button", {name: "Открыть назначения пациентов", exact: true}).click()
    await expectCourse(navigationCourseDate, null, 4, "Массаж")
    await page.reload()
    await expectCourse(navigationCourseDate, null, 4, "Массаж")
    await page.goBack()
    await page.waitForURL(url => url.pathname === "/" && url.searchParams.get("date") === navigationDay)
    await page.evaluate(() => document.documentElement.classList.add("dark"))
    const mixed = await openCluster("11:00–11:30")
    await mixed.getByRole("button", {name: /Открыть назначения пациентов.*30\.11\.2026/}).click()
    await expectCourse(navigationCourseDate, null, 4, "Массаж")
    await page.goBack()
    await page.evaluate(() => document.documentElement.classList.remove("dark"))
    const second = await openCluster("11:00–11:30")
    await second.getByRole("button", {name: /Назначить процедуру пациенту 1.*02\.12\.2026/}).click()
    await expectCourse(otherCourseDate, "1", 2, "Бассейн")
    await page.getByRole("heading", {name: "Процедуры пациента 1"}).waitFor()
    await page.reload()
    await expectCourse(otherCourseDate, "1", 2, "Бассейн")
    await page.goBack()
    const missing = await openCluster("11:00–11:30")
    await missing.getByRole("button", {name: /Назначить процедуру пациенту 1.*03\.12\.2026/}).click()
    await expectCourse(absentCourseDate, "1", 0)
    await page.getByText(/сохранённых назначений нет/).waitFor()
    await page.goBack()
    const unlinked = await openCluster("13:00–13:30")
    await unlinked.getByRole("button", {name: "Открыть назначения пациентов", exact: true}).click()
    await expectCourse(navigationDay, null, 0)
    await page.getByText(/сохранённых назначений нет/).waitFor()
    await page.goto(`${base}/schedule/patients?date=${navigationCourseDate}&patient=2`)
    await expectCourse(navigationCourseDate, "2", 4, "Массаж")
    await page.getByRole("heading", {name: "Процедуры пациента 2"}).waitFor()
    assert.deepEqual(writes, [], "Navigation must not write appointments or plans")
    assert.deepEqual(errors, [])
    console.log("PASS: calendar course links, mixed courses, selected patient, reload, back and empty course")
  } finally {
    await page.close()
  }
}
