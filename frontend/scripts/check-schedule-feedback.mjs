import assert from "node:assert/strict"
import {courseDate} from "./course-notification-fixture.mjs"

const details = Array.from({length: 27}, (_, i) => ({
  patientNumber: Math.floor(i / 9) + 1, procedureId: `test-${i+1}`, procedureName: `Тестовая процедура ${i+1}`,
  requestedCount: 3, scheduledCount: 2, missingCount: 1,
  reasonCode: "capacity", reason: "Поиск не нашёл подходящего окна.", recommendation: "Проверьте занятость кабинета.",
}))
const large = {searchStatus: "search_exhausted", scheduledCount: 73, unscheduledCount: 27,
  operation: "replace", snapshotToken: "fixture-snapshot", addedCount: 0, preservedCount: 0, removedCount: 0, preservedAppointments: [], removedAppointments: [],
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
      await page.getByRole("button", {name: "Составить расписание", exact: true}).click()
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
    await page.getByRole("button", {name: "Составить расписание", exact: true}).click()
    await panel.getByRole("heading", {name: "Предпросмотр нового расписания"}).waitFor()
    assert.match(await panel.innerText(), /Все обязательные сеансы размещены/)
    assert.doesNotMatch(await panel.innerText(), /замечаний: 1|Переместить|Отметьте ручные назначения/)
    assert.match(await panel.innerText(), /Их отсутствие не блокирует сохранение/)
    assert.equal(await trigger.count(), 0)
    assert.deepEqual(requests, ["preview", "preview", "preview"])
    await panel.getByRole("button", {name: "Составить расписание"}).click()
    await panel.getByRole("heading", {name: "Полный график невозможен"}).waitFor()
    await panel.getByRole("heading", {name: "Полный график невозможен"}).waitFor()
    assert.match(await panel.innerText(), /99 из 100/)
    assert.equal(await panel.locator("article").count(), 1)
    assert.deepEqual(requests, ["preview", "preview", "preview", "save"])
    assert.equal(new URL(page.url()).pathname, "/schedule/patients")
    await close()
    mode = "data-error"
    await run()
    await panel.getByRole("heading", {name: "Некорректный период лечения"}).waitFor()
    assert.match(await panel.innerText(), /проверьте даты поступления и выезда/)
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

export const verifyManualAppointmentSelection = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900}})
  const requests = []
  const manual = {id:"manual-keep-1",title:"Ручной сеанс",startAt:"2026-12-08T10:00",endAt:"2026-12-08T10:30",patientNumber:3,room:"Кабинет 3",generatedByPlanner:false}
  const automatic = {id:"automatic-old-1",title:"Автоматический сеанс",startAt:"2026-12-08T11:00",endAt:"2026-12-08T11:30",patientNumber:3,room:"Кабинет 3",generatedByPlanner:true}
  const appointment = id => ({id,title:`Новый сеанс ${id}`,startAt:"2026-12-09T10:00",endAt:"2026-12-09T10:30",patientNumber:3,room:"Кабинет 3"})
  const response = (keepManual) => ({
    operation:"replace",snapshotToken:keepManual?"manual-all":"manual-none",searchStatus:"complete",
    scheduledCount:2,unscheduledCount:0,warnings:[],optionalRequestedCount:0,optionalScheduledCount:0,optionalSkippedCount:0,
    addedCount:keepManual?1:2,preservedCount:keepManual?1:0,removedCount:keepManual?1:2,
    appointments:keepManual?[appointment("new-a")]:[appointment("new-a"),appointment("new-b")],
    preservedAppointments:keepManual?[manual]:[],removedAppointments:keepManual?[automatic]:[automatic,manual],
    selectableAppointments:[manual],preserveAppointmentIds:keepManual?[manual.id]:[],
    selectionRequired:keepManual,selectionConflict:keepManual?"Ручной дополнительный сеанс пересекается с обязательным назначением.":undefined,
  })
  page.on("pageerror",error=>requests.push({pageError:error.message}))
  await page.route("**/api/backend/v1/schedules/generate",async route=>{
    const body=route.request().postDataJSON()
    requests.push({preview:body.preview===true,ids:body.preserveAppointmentIds,token:body.snapshotToken})
    if(body.preview===true) return route.fulfill({status:200,json:body.preserveAppointmentIds===undefined?response(true):response(body.preserveAppointmentIds.includes(manual.id))})
    return route.fulfill({status:200,json:response(false)})
  })
  try {
    await page.goto(`${base}/schedule/patients`)
      await page.getByRole("button",{name:"Составить расписание",exact:true}).click()
    await page.locator('[data-slot="toast"]').filter({hasText:"Конфликт ручных назначений"}).waitFor()
    await page.getByRole("button",{name:/Проверить предупреждения/}).click()
    const panel=page.locator('[data-slot="sheet-content"]')
    const checkbox=panel.getByRole("checkbox",{name:/Пациент 3.*Ручной сеанс/})
    await checkbox.waitFor()
    assert.equal(await checkbox.isChecked(),true,"All manual sessions should be selected for preservation by default")
    await panel.getByRole("button",{name:"Пересчитать предпросмотр",exact:true}).waitFor()
    assert.equal(await panel.getByRole("button",{name:"Составить расписание",exact:true}).count(),0,"A conflicting default selection must not be applied")
    await checkbox.uncheck()
    assert.equal(await panel.getByRole("button",{name:"Составить расписание",exact:true}).count(),0,"A changed selection must not apply the old preview")
    assert.equal(await panel.getByText("Добавить", {exact:true}).count(),0,"Old diff must be hidden after changing selection")
    await panel.getByRole("button",{name:"Пересчитать предпросмотр",exact:true}).click()
    await panel.getByRole("button",{name:"Составить расписание",exact:true}).waitFor()
    assert.equal(await checkbox.isChecked(),false,"The refreshed preview must retain the user's explicit empty selection")
    await panel.getByRole("button",{name:"Составить расписание",exact:true}).click()
    await page.locator('[data-slot="toast"][data-type="success"]').waitFor()
    await page.waitForURL(url=>url.pathname==="/")
    assert.deepEqual(requests,[
      {preview:true,ids:undefined,token:undefined},
      {preview:true,ids:[],token:undefined},
      {preview:false,ids:[],token:"manual-none"},
    ])
    console.log("PASS: manual sessions default to preserved; deselection requires a fresh preview and is bound to apply")
  } finally {
    await page.close()
  }
}
