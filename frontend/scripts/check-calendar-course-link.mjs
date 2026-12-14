import assert from "node:assert/strict"
import {navigationDay} from "./course-notification-fixture.mjs"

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
  const expectActiveWorkspace = async (patient, procedure) => {
    await page.waitForURL(url => url.pathname === "/schedule/patients" &&
      !url.searchParams.has("date") && !url.searchParams.has("planId") &&
      url.searchParams.get("patient") === (patient ?? null), {timeout: 10000})
    const list = page.getByRole("complementary", {name: "Список пациентов"})
    await list.getByText("4 в списке", {exact: true}).waitFor()
    if (procedure) {
      const field = page.getByRole("spinbutton", {name: `Количество сеансов: ${procedure}`})
      await field.waitFor()
      assert.equal(await field.inputValue(), "2")
    }
    await page.getByText("Рабочий план", {exact: true}).waitFor()
  }
  try {
    await page.goto(base + calendar)
    const first = await openCluster("09:00–09:30")
    await first.getByRole("button", {name: "Открыть назначения пациентов", exact: true}).click()
    await expectActiveWorkspace(null, "Массаж")
    await page.reload()
    await expectActiveWorkspace(null, "Массаж")
    await page.goBack()
    await page.waitForURL(url => url.pathname === "/" && url.searchParams.get("date") === navigationDay)
    await page.evaluate(() => document.documentElement.classList.add("dark"))
    const mixed = await openCluster("11:00–11:30")
    await mixed.getByRole("button", {name: "Открыть назначения пациентов", exact: true}).click()
    await expectActiveWorkspace(null, "Массаж")
    await page.goBack()
    await page.evaluate(() => document.documentElement.classList.remove("dark"))
    const second = await openCluster("11:00–11:30")
    await second.getByRole("button", {name: /Назначить процедуру пациенту 1/}).click()
    await expectActiveWorkspace("1", "Массаж")
    await page.getByRole("heading", {name: "Процедуры пациента 1"}).waitFor()
    await page.reload()
    await expectActiveWorkspace("1", "Массаж")
    await page.goBack()
    const third = await openCluster("11:00–11:30")
    await third.getByRole("button", {name: /Назначить процедуру пациенту 2/}).click()
    await expectActiveWorkspace("2", "Бассейн")
    await page.getByRole("heading", {name: "Процедуры пациента 2"}).waitFor()
    await page.reload()
    await expectActiveWorkspace("2", "Бассейн")
    await page.goBack()
    const unlinked = await openCluster("13:00–13:30")
    await unlinked.getByRole("button", {name: "Открыть назначения пациентов", exact: true}).click()
    await expectActiveWorkspace(null, "Массаж")
    await page.goto(`${base}/schedule/patients?date=2099-01-01&planId=00000000-0000-0000-0000-000000000000&patient=2`)
    await expectActiveWorkspace("2", "Бассейн")
    assert.deepEqual(writes, [], "Navigation must not write appointments or plans")
    assert.deepEqual(errors, [])
    console.log("PASS: calendar links always open the single active workspace; date/plan query identity is discarded")
  } finally {
    await page.close()
  }
}
