import assert from "node:assert/strict"
import {courseDate} from "./course-notification-fixture.mjs"

const details = Array.from({length: 27}, (_, i) => ({
  patientNumber: Math.floor(i / 9) + 1, procedureId: `test-${i+1}`, procedureName: `Тестовая процедура ${i+1}`,
  requestedCount: 3, scheduledCount: 2, missingCount: 1,
  reasonCode: "capacity", reason: "Поиск не нашёл подходящего окна.", recommendation: "Проверьте занятость кабинета.",
}))
const large = {searchStatus: "search_exhausted", scheduledCount: 73, unscheduledCount: 27,
  unscheduledDetails: [...details, {...details[0], procedureId: "extra", procedureName: "Ароматерапия", missingCount: 2}],
  optionalRequestedCount: 12, optionalScheduledCount: 0, optionalSkippedCount: 12,
  warnings: ["Пациент 3: проверьте доступность кабинета.", "Общее замечание."], appointments: []}
const small = {...large, searchStatus: "infeasible", scheduledCount: 99, unscheduledCount: 1,
  unscheduledDetails: [details[26]], infeasibilityProof: "Доказанное ограничение: доступен только один день.", warnings: []}
const complete = {...large, searchStatus: "complete", scheduledCount: 100, unscheduledCount: 0, unscheduledDetails: [], warnings: []}

export const verifyScheduleFeedback = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 390, height: 844}})
  const errors = [], requests = []
  let mode = "large"
  page.on("pageerror", error => errors.push(error.message))
  await page.route("**/api/backend/v1/schedules/generate", async route => {
    const preview = route.request().postDataJSON().preview === true
    requests.push(preview ? "preview" : "save")
    if (mode === "save-error" && !preview) return route.fulfill({status: 422, json: {...small, error: "some procedures do not fit"}})
    if (mode === "data-error") return route.fulfill({status: 422, json: {error: "invalid treatment period"}})
    if (mode === "network-error") return route.abort()
    await route.fulfill({status: 200, json: mode === "large" ? large : mode === "small" ? small : complete})
  })
  try {
    await page.goto(`${base}/schedule/patients?date=${courseDate}`)
    const panel = page.locator('[data-slot="sheet-content"]')
    const trigger = page.getByRole("button", {name: /Проверить предупреждения/})
    const run = async () => {
      await page.getByRole("button", {name: "Составить курс процедур"}).click()
      const notice = page.locator('[data-slot="toast"]').filter({hasText: /Подробности — в «Проверить предупреждения»/})
      await notice.waitFor()
      assert.equal(await panel.count(), 0)
      assert.ok((await notice.innerText()).length < 240, "Toast should be brief")
      assert.equal(await notice.locator("article").count(), 0)
      if (mode === "large") {
        assert.match(await notice.innerText(), /Не размещено обязательных сеансов: 27/)
        assert.equal((await trigger.innerText()).replace(/\s+/g, " "), "Проверить предупреждения 29")
      }
      assert.match(await trigger.getAttribute("class"), /bg-amber-50/)
      await notice.locator('button[aria-label="Закрыть уведомление"]').click()
      await trigger.click()
      await panel.waitFor()
    }
    const close = async () => {
      await panel.getByRole("button", {name: "Закрыть", exact: true}).click()
      await panel.waitFor({state: "hidden"})
    }
    await run()
    await panel.getByRole("heading", {name: "Не найден полный график"}).waitFor()
    assert.match(await panel.innerText(), /73 из 100/)
    assert.match(await panel.innerText(), /Не размещено: 27/)
    assert.match(await panel.innerText(), /Не рассчитывались/)
    assert.match(await panel.innerText(), /Расписание не сохранено/)
    assert.equal(await panel.locator("article").count(), 27)
    assert.equal(await panel.getByText("Ароматерапия", {exact: true}).count(), 0)
    assert.equal(await panel.getByRole("button", {name: "Продолжить", exact: true}).count(), 0)
    assert.equal(await panel.getByText("Тестовая процедура 27", {exact: true}).isVisible(), false)
    await panel.locator("summary").filter({hasText: "Пациент 3 · не размещено 9"}).click()
    await panel.getByText("Тестовая процедура 27", {exact: true}).waitFor()
    assert.match(await panel.innerText(), /Результат поиска:/)
    assert.match(await panel.innerText(), /Что проверить:/)
    const bounds = await panel.boundingBox()
    assert.ok(bounds && bounds.x >= -1 && bounds.x + bounds.width <= 391, "Panel must fit mobile viewport")
    const light = await panel.evaluate(el => getComputedStyle(el).backgroundColor)
    await page.evaluate(() => document.documentElement.classList.add("dark"))
    const dark = await panel.evaluate(el => getComputedStyle(el).backgroundColor)
    assert.notEqual(dark, light, "Panel must use theme tokens")
    await close()
    await trigger.click()
    await panel.getByRole("heading", {name: "Не найден полный график"}).waitFor()
    await close()
    mode = "small"
    await run()
    await panel.getByRole("heading", {name: "Полный график невозможен"}).waitFor()
    assert.match(await panel.innerText(), /доступен только один день/)
    assert.equal(await panel.locator("article").count(), 1)
    await close()
    mode = "save-error"
    await run()
    await panel.getByRole("heading", {name: "Полный график невозможен"}).waitFor()
    assert.match(await panel.innerText(), /99 из 100/)
    assert.equal(await panel.locator("article").count(), 1)
    assert.deepEqual(requests, ["preview", "preview", "preview", "save"])
    assert.equal(new URL(page.url()).pathname, "/schedule/patients")
    await close()
    mode = "data-error"
    await run()
    await panel.getByRole("heading", {name: "Проверьте назначения пациентов"}).waitFor()
    assert.equal(await panel.getByRole("heading", {name: "Обязательные сеансы"}).count(), 0)
    await close()
    mode = "network-error"
    await run()
    await panel.getByRole("heading", {name: "Не удалось связаться с программой"}).waitFor()
    assert.deepEqual(requests, ["preview", "preview", "preview", "save", "preview", "preview"])
    assert.deepEqual(errors, [])
    console.log("PASS: 27 missing rows, optional separation, mobile/themes, reopen/retry, save-time 422, data and network errors")
  } finally {
    await page.close()
  }
}
