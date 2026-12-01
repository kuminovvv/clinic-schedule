import assert from "node:assert/strict"
import {courseDate} from "./course-notification-fixture.mjs"

const complete = {appointments: [], scheduledCount: 2, unscheduledCount: 0,
  searchStatus: "complete", optionalRequestedCount: 2, optionalScheduledCount: 1,
  optionalSkippedCount: 1, warnings: [], unscheduledDetails: []}

const verifyMalformedPreview = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}})
  const errors = [], requests = []
  const invalidCases = [
    {searchStatus: "unexpected"}, {searchStatus: undefined}, {warnings: "unexpected"},
    {warnings: undefined}, {warnings: ["Предупреждение", 42]}, {warnings: [" "]},
    {optionalRequestedCount: 3}, {optionalSkippedCount: -1}, {optionalScheduledCount: undefined},
    {scheduledCount: 0}, {scheduledCount: "2"}, {unscheduledCount: 1},
    {searchStatus: "infeasible", unscheduledCount: 1, optionalScheduledCount: 0, optionalSkippedCount: 2},
    {searchStatus: "search_exhausted", unscheduledCount: 1},
    {draftBasis: "a".repeat(64), draftProtected:{mandatory:0,optional:0}},
    {draftBasis: "invalid", draftProtected:{mandatory:2,optional:1}},
    {draftBasis: "a".repeat(64), draftProtected:{mandatory:2,optional:0}},
  ]
  let response = complete
  page.on("pageerror", error => errors.push(error.message))
  await page.route("**/api/backend/v1/schedules/generate", async route => {
    const preview = route.request().postDataJSON().preview === true
    requests.push(preview ? "preview" : "save")
    await route.fulfill({status: 200, json: preview ? response : complete})
  })
  try {
    await page.goto(`${base}/schedule/patients?date=${courseDate}`)
    for (const changes of invalidCases) {
      response = {...complete, ...changes}
      await page.getByRole("button", {name: "Составить курс процедур"}).click()
      const notice = page.locator('[data-slot="toast"][data-type="error"]').filter({hasText: "Не удалось прочитать полученные данные"})
      await notice.waitFor()
      await notice.locator('button[aria-label="Закрыть уведомление"]').click()
      await page.getByRole("button", {name: "Проверить предупреждения 1", exact: true}).click()
      const panel = page.locator('[data-slot="sheet-content"]')
      await panel.getByRole("heading", {name: "Не удалось прочитать полученные данные"}).waitFor()
      assert.equal(await panel.getByRole("button", {name: "Продолжить", exact: true}).count(), 0)
      assert.equal(await panel.getByRole("button", {name: "Редактировать расписание вручную", exact: true}).count(), 0)
      await panel.getByRole("button", {name: "Закрыть", exact: true}).click()
      await panel.waitFor({state: "hidden"})
      assert.equal(new URL(page.url()).pathname, "/schedule/patients")
    }
    assert.deepEqual(requests, invalidCases.map(() => "preview"))
    assert.deepEqual(errors, [])
    console.log(`PASS: ${invalidCases.length} malformed preview responses block save`)
  } finally { await page.close() }
}

const verifyRevertedConfirmation = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}})
  const requests = [], errors = []
  page.on("pageerror", error => errors.push(error.message))
  await page.route("**/api/backend/v1/schedules/generate", async route => {
    const preview = route.request().postDataJSON().preview === true
    requests.push(preview ? "preview" : "save")
    await route.fulfill({status: 200, json: preview ? {...complete, warnings: ["Проверьте правила курса."]} : complete})
  })
  try {
    await page.goto(`${base}/schedule/patients?date=${courseDate}`)
    const input = page.getByRole("spinbutton", {name: "Количество сеансов: Массаж"})
    const original = await input.inputValue()
    const changeCount = async value => {
      const saved = page.waitForResponse(res => res.url().includes("/v1/day-plans") && res.request().method() === "PUT" && res.request().postDataJSON().plans[0].procedureCounts.required === Number(value))
      await input.fill(value)
      assert.ok((await saved).ok())
    }
    // Normalize the fixture first so the final content really equals the initial snapshot.
    await changeCount(String(Number(original) + 1))
    await changeCount(original)
    const run = async () => {
      await page.getByRole("button", {name: "Составить курс процедур"}).click()
      const notice = page.locator('[data-slot="toast"][data-type="constraint"]').filter({hasText: "Проверьте ограничения курса"})
      await notice.waitFor()
      await notice.locator('button[aria-label="Закрыть уведомление"]').click()
      await page.getByRole("button", {name: "Проверить предупреждения 1", exact: true}).click()
    }
    const panel = page.locator('[data-slot="sheet-content"]')
    await run()
    await panel.getByRole("button", {name: "Продолжить", exact: true}).waitFor()
    await panel.getByRole("button", {name: "Вернуться к назначениям"}).click()
    await panel.waitFor({state: "hidden"})
    await changeCount(String(Number(original) + 1))
    await page.getByRole("button", {name: "Проверить предупреждения 0", exact: true}).waitFor()
    await changeCount(original)
    await page.getByRole("button", {name: "Проверить предупреждения 0", exact: true}).click()
    await panel.getByRole("heading", {name: "Результат расчёта устарел"}).waitFor()
    assert.equal(await panel.getByRole("button", {name: "Продолжить", exact: true}).count(), 0)
    assert.deepEqual(requests, ["preview"])
    await panel.getByRole("button", {name: "Закрыть", exact: true}).click()
    await panel.waitFor({state: "hidden"})
    await run()
    await panel.getByRole("button", {name: "Продолжить", exact: true}).click()
    await page.waitForURL(url => url.pathname === "/")
    assert.deepEqual(requests, ["preview", "preview", "save"])
    assert.deepEqual(errors, [])
    console.log("PASS: reverting assignments cannot revive old confirmation; new preview restores confirmation")
  } finally { await page.close() }
}

export const verifyGenerationGuards = async (browser, base) => {
  await verifyMalformedPreview(browser, base)
  await verifyRevertedConfirmation(browser, base)
}
