import assert from "node:assert/strict"
import {courseDate} from "./course-notification-fixture.mjs"

export const verifyFrequencyToast = async (browser, base) => {
  for (const viewport of [{width: 1440, height: 900}, {width: 390, height: 844}]) {
    const page = await browser.newPage({viewport})
    const errors = [], writes = []
    page.on("pageerror", error => errors.push(error.message))
    page.on("request", req => {
      if (req.url().includes("/api/backend/v1/day-plans") && req.method() === "PUT") writes.push(req.postDataJSON())
    })
    try {
      await page.goto(`${base}/schedule/patients?date=${courseDate}`)
      const input = page.getByRole("spinbutton", {name: "Количество сеансов: Массаж"})
      await input.fill("9")
      const toast = page.locator('[data-slot="toast"][data-type="constraint"]').filter({hasText: "Проверьте назначения пациента"})
      await toast.waitFor()
      const body = await toast.innerText()
      assert.match(body, /Пациент 1: «Массаж»/)
      assert.match(body, /Назначено: 9 сеансов\.\nМаксимум за 10 дней: 8 сеансов\./)
      assert.match(body, /Подробности — в «Проверить предупреждения»/)
      assert.doesNotMatch(body, /Минимальный срок|Что делать:|согласованию с врачом/)
      const overflow = await toast.evaluate(el => [...el.querySelectorAll("div,p")].some(node => getComputedStyle(node).overflowY === "auto" && node.scrollHeight > node.clientHeight + 1))
      assert.equal(overflow, false, "Frequency message should fit without scrolling")
      assert.deepEqual(writes, [], "Invalid assignment must not be autosaved")
      await toast.locator('button[aria-label="Закрыть уведомление"]').click({timeout: 5000})
      await toast.waitFor({state: "hidden"})
      const trigger = page.getByRole("button", {name: "Проверить предупреждения 1", exact: true})
      assert.match(await trigger.getAttribute("class"), /bg-amber-50/)
      const panel = page.locator('[data-slot="sheet-content"]')
      assert.equal(await panel.count(), 0)
      await trigger.click()
      await panel.locator("summary").filter({hasText: "Пациент 1"}).click()
      await panel.getByText(/Максимум за 10 дней: 8 сеансов/).waitFor()
      assert.match(await panel.innerText(), /Минимальный срок: 11 дней/)
      assert.match(await panel.innerText(), /Что делать:/)
      assert.match(await panel.innerText(), /согласованию с врачом/)
      await panel.getByRole("button", {name: "Закрыть", exact: true}).click()
      await panel.waitFor({state: "hidden"})
      await input.fill("2")
      await trigger.waitFor({state: "hidden"})
      assert.deepEqual(errors, [])
    } finally {
      await page.close()
    }
  }
  console.log("PASS: readable frequency toast, no scroll on desktop/mobile, persistent details, no invalid autosave")
}
