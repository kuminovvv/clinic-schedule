import assert from "node:assert/strict"
import {navigationDay, navigationPlanId, navigationPatientThreeCourseId, navigationCourseDate} from "./course-notification-fixture.mjs"

export const verifyDesktopCalendar = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}, timezoneId: "Asia/Omsk"})
  const errors = []
  const writes = []
  await page.addInitScript(() => {
    window.print = () => {document.documentElement.dataset.printRequested = "true"}
  })
  page.on("pageerror", error => errors.push(error.message))
  page.on("request", request => {
    if (request.url().includes("/api/backend/v1/appointments") && request.method() !== "GET") writes.push(request.method())
  })
  const cluster = page.getByRole("button", {name: /с 09:00 по 09:30\./})
  const panel = page.getByRole("dialog", {name: "Сеансы в группе"})
  try {
    await page.clock.setFixedTime(new Date("2026-12-07T00:00:00Z"))
    await page.goto(`${base}/?date=${navigationDay}`)
    await cluster.waitFor()
    let pdfSnapshotRead = false
    await page.route(url => url.pathname.endsWith("/api/backend/v1/appointments") && url.searchParams.get("from") === "2026-12-07", async route => {
      if (pdfSnapshotRead) return route.continue()
      pdfSnapshotRead = true
      const response = await route.fetch()
      const current = await response.json()
      const latest = {
        id:"pdf-latest",title:"Пациент 99 · Актуальная запись PDF",description:"Добавлена перед экспортом",color:"purple",
        status:"scheduled",patientNumber:99,procedureId:"required",room:"Кабинет PDF",
        startAt:`${navigationDay}T15:00:00`,endAt:`${navigationDay}T15:30:00`,
      }
      const cancelled = {
        id:"pdf-cancelled",title:"Пациент 98 · Отменённая запись",description:"",color:"orange",
        status:"cancelled",patientNumber:98,room:"Кабинет 2",
        startAt:`${navigationDay}T15:30:00`,endAt:`${navigationDay}T16:00:00`,
      }
      await route.fulfill({response,json:[...current,latest,cancelled]})
    })
    const pdfButton = page.getByTestId("calendar-export-pdf")
    await pdfButton.click()
    const printReport = page.getByTestId("calendar-print-report")
    await printReport.waitFor({state:"attached"})
    assert.equal(await page.locator("html").getAttribute("data-print-requested"), "true", "Export must open the browser PDF/print flow")
    assert.equal(await printReport.locator("[data-pdf-appointment]").count(), 14, "The PDF must use the fresh backend snapshot taken at export time")
    assert.match(await printReport.innerText(), /Актуальная запись PDF/)
    assert.match(await printReport.innerText(), /Отменена/)
    assert.equal(await printReport.evaluate(element => getComputedStyle(element).display), "none", "The report must not be visible in the normal calendar UI")
    await page.emulateMedia({media:"print"})
    assert.equal(await printReport.evaluate(element => getComputedStyle(element).display), "block", "Print media must reveal only the printable report")
    const pdf = await page.pdf({format:"A4",landscape:true,printBackground:true})
    assert.equal(pdf.subarray(0,4).toString("ascii"), "%PDF", "The browser must produce a valid PDF document")
    await page.emulateMedia({media:"screen"})
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")))
    await printReport.waitFor({state:"detached"})

    const sidebarBounds = await page.locator("[data-app-sidebar]").boundingBox()
    const calendarBounds = await page.getByTestId("calendar-surface").boundingBox()
    const viewportWidth = await page.evaluate(() => document.documentElement.clientWidth)
    assert.equal(await page.locator("body > header").count(), 0, "The horizontal site header must be removed")
    assert.equal(await page.getByText("Планирование и управление расписанием", {exact:true}).count(), 0)
    assert.equal(await page.getByText("Рабочий календарь", {exact:true}).count(), 0)
    assert.ok(sidebarBounds && calendarBounds)
    assert.ok(calendarBounds.x >= sidebarBounds.x + sidebarBounds.width - 1, "The calendar must remain clear of the navigation sidebar")
    assert.ok(calendarBounds.width >= viewportWidth - sidebarBounds.width - 48, "The calendar card should fill almost all available page width")
    assert.ok(calendarBounds.x + calendarBounds.width >= viewportWidth - 32, "The calendar should leave only a small right margin")

    const weekday = await page.locator(`[data-calendar-day="${navigationDay}"]`).boundingBox()
    const weekend = await page.locator('[data-calendar-day="2026-12-12"]').boundingBox()
    assert.ok(weekend.width < weekday.width * 0.6, "Closed days must occupy less width")

    await cluster.click()
    await panel.waitFor()
    const drag = panel.getByRole("button", {name: /Перетащить Пациент 1/}).first()
    const from = await drag.boundingBox()
    const to = await page.locator('[data-calendar-day="2026-12-09"] [data-calendar-slot="600"]').boundingBox()
    assert.ok(from && to)
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2)
    await page.mouse.down()
    await panel.waitFor({state: "hidden"})
    await page.mouse.move(to.x + to.width / 2, to.y + 2, {steps: 12})
    await page.mouse.up()
    const confirmation = page.getByRole("dialog", {name: "Подтвердить новое время?"})
    await confirmation.waitFor()
    await confirmation.getByRole("button", {name: "Оставить как есть"}).click()
    await confirmation.waitFor({state: "hidden"})
    assert.deepEqual(writes, [], "Cancelling a drag must not mutate the backend")

    await page.getByRole("button", {name: "День", exact: true}).click()
    await page.locator("[data-appointment-card]").first().waitFor()
    assert.equal(await page.locator("[data-appointment-cluster]").count(), 0)
    assert.equal(await page.locator("[data-appointment-card]").count(), 12, "Day mode must show every individual session")

    await page.getByRole("button", {name: "По пациентам", exact: true}).click()
    const matrix = page.getByRole("table", {name: "Недельное расписание по пациентам"})
    await matrix.waitFor()
    assert.ok(await matrix.getByRole("rowheader", {name: /Пациент 1/}).count())
    const activePatientTab = page.getByRole("tab", {name: /Пациент 1 · курс ·/})
    await activePatientTab.waitFor()
    const patientTabLabels = await page.getByRole("tab").allTextContents()
    assert.ok(patientTabLabels.every(label => !label.includes(navigationPatientThreeCourseId.slice(0, 8)) && !label.includes(navigationPlanId.slice(0, 8))), "Course and plan UUIDs must not be shown in patient filters")
    assert.equal(await page.getByRole("tab", {name: /Пациент 1 · курс/}).count(), 1, "Only one active course per patient is exposed in the calendar filter")
    const patientRowHeader = await matrix.getByRole("rowheader", {name:/Пациент 1/}).first().innerText()
    assert.match(patientRowHeader, /Курс лечения/)
    assert.ok(!patientRowHeader.includes(navigationPatientThreeCourseId.slice(0, 8)), "Course UUID must not be shown in patient overview rows")
    await activePatientTab.click()
    await matrix.getByRole("button", {name: /Пациент 1 · Тест same-1/}).waitFor()
    assert.equal(await matrix.getByRole("button", {name: /Тест mixed-c/}).count(), 0, "Selecting a patient must show only that active course")
    await pdfButton.click()
    await page.waitForFunction(() => {
      const button = document.querySelector('[data-testid="calendar-export-pdf"]')
      return Boolean(button && !button.disabled)
    })
    assert.equal(await printReport.locator("[data-pdf-appointment]").count(), 2, "PDF export must preserve the active patient/course filter")
    assert.equal(await printReport.getAttribute("data-print-view"), "agenda", "Patient view must use its own PDF layout")
    assert.equal(await printReport.locator('table[aria-label="PDF расписание по пациентам"]').count(), 1, "Patient PDF must group appointments by patient/course and weekday")
    assert.match(await printReport.innerText(), /Тест same-1/)
    assert.match(await printReport.innerText(), /Тест mixed-a/)
    assert.doesNotMatch(await printReport.innerText(), /Тест mixed-c|Актуальная запись PDF/)
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")))
    await printReport.waitFor({state:"detached"})
    await page.getByRole("tab", {name: "Все пациенты", exact: true}).click()
    await page.getByRole("button", {name: "По кабинетам", exact: true}).click()
    const roomGridForPdf = page.getByTestId("weekly-room-grid")
    await roomGridForPdf.waitFor()
    await pdfButton.click()
    await page.waitForFunction(() => {
      const button = document.querySelector('[data-testid="calendar-export-pdf"]')
      return Boolean(button && !button.disabled)
    })
    assert.equal(await printReport.getAttribute("data-print-view"), "rooms", "Room view must use its own PDF layout")
    assert.equal(await printReport.locator('table[aria-label="PDF расписание по кабинетам"]').count(), 1)
    assert.match(await printReport.innerText(), /Свободно/)
    assert.match(await printReport.innerText(), /Перерыв/)
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")))
    await printReport.waitFor({state:"detached"})
    await page.getByRole("button", {name: "По пациентам", exact: true}).click()
    await matrix.waitFor()
    await matrix.getByRole("button", {name: /Пациент 1 · Тест same-1/}).click()
    const edit = page.getByRole("dialog", {name: "Редактировать запись"})
    await edit.waitFor()
    assert.equal(await edit.getByRole("button", {name: "Перенести весь курс"}).count(), 0)
    assert.equal(await edit.getByRole("button", {name: "Копировать", exact: true}).count(), 0)
    await edit.getByRole("button", {name: "Отмена", exact: true}).click()
    await edit.waitFor({state: "hidden"})

    await page.getByRole("button", {name: "Свернуть боковое меню"}).click()
    await page.locator('[data-app-sidebar="collapsed"]').waitFor()
    const sidebar = await page.locator('[data-app-sidebar="collapsed"]').boundingBox()
    assert.ok(sidebar.width <= 80)
    const collapsedCalendar = await page.getByTestId("calendar-surface").boundingBox()
    const collapsedViewportWidth = await page.evaluate(() => document.documentElement.clientWidth)
    assert.ok(collapsedCalendar && collapsedCalendar.width >= collapsedViewportWidth - sidebar.width - 48, "The calendar should expand when the sidebar is collapsed")
    await page.reload()
    await page.locator('[data-app-sidebar="collapsed"]').waitFor()
    await page.getByRole("button", {name: "Развернуть боковое меню"}).click()
    await page.locator('[data-app-sidebar="expanded"]').waitFor()

    await page.getByTestId("availability-open").click()
    const availability = page.getByTestId("availability-dialog")
    await availability.waitFor()
    await availability.getByLabel("Длительность свободного окна").selectOption("30")
    await availability.getByTestId("availability-candidate").first().click()
    await availability.getByTestId("availability-slot").first().waitFor()
    const box = await availability.boundingBox()
    assert.ok(box.y >= 0 && box.y + box.height <= 900)
    await availability.getByTestId("availability-slot").first().click()
    const createDialog = page.getByRole("dialog", {name: "Новая запись"})
    await createDialog.waitFor()
    await createDialog.getByRole("combobox", {name: "Пациент записи"}).waitFor()
    assert.equal(await createDialog.getByRole("combobox", {name: "Курс пациента"}).count(), 0, "A search without a patient must still open an ordinary appointment")
    assert.deepEqual(writes, [])
    assert.deepEqual(errors, [])
    console.log("PASS: desktop calendar — compact closed days, unobstructed group drag, cancelled move, individual day sessions, single-active-course patient filter, sidebar persistence and availability")
  } finally {
    await page.close()
  }
}

export const verifyRoomGrid = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
  const errors = []
  page.on("pageerror",error=>errors.push(error.message))
  try {
    await page.clock.setFixedTime(new Date("2026-12-07T00:00:00Z"))
    await page.goto(`${base}/?date=${navigationDay}`)
    await page.getByRole("button",{name:"По кабинетам",exact:true}).click()
    const table = page.getByRole("table",{name:"Недельное расписание по кабинетам"})
    await table.waitFor()
    for (const room of ["required","extra","pool","bath"]) {
      await table.getByRole("rowheader",{name:new RegExp(room)}).waitFor()
    }
    const general = table.getByRole("button",{name:/Запись unlinked-1, все кабинеты/})
    assert.ok(await general.count() >= 1,"General appointments must block every cabinet")
    const free = table.getByRole("button",{name:new RegExp(`Кабинет bath, ${navigationDay}: свободно .*найти время`) }).first()
    await free.waitFor()
    const columns = await table.locator("colgroup col").evaluateAll(items=>items.map(item=>Math.round(item.getBoundingClientRect().width)))
    assert.ok(columns[6] <= 80 && columns[7] <= 80,"Closed weekend columns must be compact")
    await free.click()
    const dialog = page.getByTestId("availability-dialog")
    await dialog.waitFor()
    assert.equal(await dialog.getByLabel("Кабинет поиска").inputValue(),"room:bath")
    assert.equal(await dialog.getByLabel("Пациент поиска").inputValue(),"")
    await dialog.getByTestId("availability-candidate").first().waitFor()
    assert.deepEqual(errors,[])
    console.log("PASS: room overview — all catalog rooms, organization-wide blockers, compact weekends and room-prefilled availability search")
  } finally {
    await page.close()
  }
}

export const verifyAvailabilityRecovery = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
  const errors = []
  let armed = false
  let failedOnce = false
  page.on("pageerror",error=>errors.push(error.message))
  await page.route("**/api/backend/v1/appointments**",async route=>{
    const url = new URL(route.request().url())
    if (!url.searchParams.has("from")) return route.continue()
    if (armed && !failedOnce) {
      failedOnce = true
      return route.fulfill({status:503,json:{error:"temporary test failure"}})
    }
    return route.continue()
  })
  try {
    await page.goto(`${base}/?date=${navigationDay}`)
    await page.waitForLoadState("networkidle")
    armed = true
    await page.getByTestId("availability-open").click()
    const dialog = page.getByTestId("availability-dialog")
    await dialog.getByRole("alert").waitFor()
    assert.equal(await dialog.getByTestId("availability-candidate").count(),0,"Failed requests must not leave stale slot results visible")
    await dialog.getByRole("button",{name:"Повторить поиск"}).click()
    await dialog.getByTestId("availability-candidate").first().waitFor()
    assert.equal(failedOnce,true)
    assert.deepEqual(errors,[])
    console.log("PASS: availability search — request failure hides stale slots and retry reloads current results")
  } finally {
    await page.close()
  }
}

export const verifyAvailabilitySelectOpensCourseSession = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
  const errors = []
  const courseWrites = []
  page.on("pageerror",error=>errors.push(error.message))
  await page.route(url=>url.pathname==="/api/backend/v1/procedures",route=>route.fulfill({status:200,json:[{
    id:"availability-session-procedure",name:"Лечебный массаж",durationMinutes:30,preparationMinutes:0,isRelaxing:false,isOptional:false,
    minIntervalDays:1,defaultWeeklyCount:7,defaultSessionCount:1,room:"",
  }]}))
  await page.route(url=>url.pathname==="/api/backend/v1/course-sessions",async route=>{
    courseWrites.push(route.request().postDataJSON())
    return route.fulfill({status:201,json:{id:"availability-session-created",...courseWrites.at(-1)}})
  })
  try {
    await page.clock.setFixedTime(new Date("2026-12-07T00:00:00Z"))
    await page.goto(`${base}/?date=${navigationDay}`)
    await page.getByRole("tab",{name:"Пациент 1 · курс лечения",exact:true}).click()
    await page.getByTestId("availability-open").click()
    const search = page.getByTestId("availability-dialog")
    await search.waitFor()
    assert.equal(await search.getByLabel("Пациент поиска").inputValue(),"1")
    await search.getByLabel("Длительность свободного окна").selectOption("30")
    const candidate = search.getByTestId("availability-candidate").first()
    await candidate.waitFor()
    const candidateDetails = await candidate.locator("span").allInnerTexts()
    const [expectedStart,expectedEnd] = candidateDetails[1].split("–")
    const expectedRoom = candidateDetails[2]
    await candidate.click()
    await search.getByTestId("availability-slot").click()

    const dialog = page.getByRole("dialog",{name:"Новая запись"})
    await dialog.waitFor()
    const courseSelect = dialog.getByRole("combobox",{name:"Курс пациента"})
    const procedureSelect = dialog.getByRole("combobox",{name:"Процедура для курса"})
    await courseSelect.waitFor()
    await procedureSelect.waitFor()
    assert.match(await courseSelect.innerText(),/Пациент 1 · лечение 01\.12\.2026/,"The selected course identity must be prefilled")
    await page.waitForFunction(() => document.querySelector('[aria-label="Процедура для курса"]')?.textContent?.includes("Лечебный массаж"))
    assert.equal(await dialog.getByLabel("Начало").inputValue(),expectedStart,"The selected slot start must be preserved")
    assert.equal(await dialog.getByLabel("Окончание").inputValue(),expectedEnd,"A matching catalog procedure must preserve the selected slot duration")
    assert.equal(await dialog.getByLabel("Кабинет записи").inputValue(),expectedRoom,"The selected slot room must be prefilled")
    assert.equal(await dialog.getByPlaceholder("Название процедуры").inputValue(),"Пациент 1 · Лечебный массаж")
    assert.equal(await dialog.getByRole("combobox",{name:"Пациент записи"}).count(),0,"Course-session mode must be active without switching tabs manually")
    assert.equal(courseWrites.length,0,"Opening the prefilled course-session form must not save anything")
    assert.deepEqual(errors,[])
    console.log("PASS: choosing a patient availability slot opens the prefilled course-session form with its course, procedure, time and room")
  } finally {
    await page.close()
  }
}

export const verifyAppointmentWrites = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}, timezoneId: "Asia/Omsk"})
  const errors = []
  page.on("pageerror", error => errors.push(error.message))
  const original = {id: "standalone-calendar-test", title: "Проверка копирования", description: "Тестовая заметка", room: "Кабинет 3", color: "purple", status: "scheduled", generatedByPlanner: false, startAt: `${navigationDay}T09:00`, endAt: `${navigationDay}T09:30`}
  const data = new Map([[original.id, original]])
  const writes = []
  const courseWrites = []
  let rejectMove = false
  await page.route(url => url.pathname === "/api/backend/v1/day-plans/courses", route => route.fulfill({status:200,json:[{
    planId:navigationPlanId,courseId:navigationPatientThreeCourseId,planDate:"2026-11-30",planName:"Навигационный план",patientNumber:3,arrivalDate:navigationDay,departureDate:"2026-12-31",severity:"medium",
  }]}))
  await page.route(url => url.pathname === "/api/backend/v1/procedures", route => route.fulfill({status:200,json:[{
    id:"test-massage",name:"Лечебный массаж",durationMinutes:30,preparationMinutes:10,isRelaxing:false,isOptional:false,
    minIntervalDays:1,defaultWeeklyCount:7,defaultSessionCount:1,room:"Кабинет 3",
  }]}))
  await page.route(url => url.pathname === "/api/backend/v1/course-sessions", async route => {
    const body = route.request().postDataJSON()
    courseWrites.push(body)
    const saved = {id:"course-session-test",...body,status:"scheduled",generatedByPlanner:true,manuallyModified:true,patientNumber:body.patientNumber,
      procedureId:body.procedureId,sourcePlanId:body.planId,sourceCourseId:body.courseId,sourcePlanDate:"2026-11-30",optional:false}
    data.set(saved.id,saved)
    return route.fulfill({status:201,json:saved})
  })
  await page.route(url => url.pathname === "/api/backend/v1/appointments" || url.pathname.startsWith("/api/backend/v1/appointments/"), async route => {
    const request = route.request()
    if (request.method() === "GET") {
      const url = new URL(request.url())
      const from = url.searchParams.get("from") ?? ""
      const to = url.searchParams.get("to") ?? "9999"
      return route.fulfill({status: 200, json: [...data.values()].filter(item => item.startAt.slice(0, 10) >= from && item.startAt.slice(0, 10) < to)})
    }
    assert.equal(request.method(), "PUT")
    const body = request.postDataJSON()
    writes.push(body)
    if (rejectMove) return route.fulfill({status: 409, json: {error: "appointment time is already occupied"}})
    data.set(body.id, body)
    return route.fulfill({status: 200, json: body})
  })
  const card = page.locator("[data-appointment-card]").filter({hasText: original.title})
  try {
    await page.clock.setFixedTime(new Date("2026-12-07T00:00:00Z"))
    await page.goto(`${base}/?date=${navigationDay}`)
    await card.waitFor()
    await card.click()
    const edit = page.getByRole("dialog", {name: "Редактировать запись"})
    await edit.getByRole("button", {name: "Копировать", exact: true}).click()
    const copy = page.getByRole("dialog", {name: "Копия записи"})
    await copy.waitFor()
    assert.equal(await copy.getByPlaceholder("Например, планёрка").inputValue(), original.title)
    assert.equal(await copy.getByLabel("Кабинет записи").inputValue(), original.room)
    assert.equal(await copy.getByPlaceholder("Заметки без персональных данных").inputValue(), original.description)
    assert.match(await copy.getByLabel("Цвет записи").innerText(), /Фиолетовый/)
    await copy.getByRole("button", {name: "Создать копию"}).click()
    await copy.waitFor({state: "hidden"})
    await page.waitForFunction(() => document.querySelectorAll("[data-appointment-card]").length === 2)
    assert.equal(writes.length, 1)
    assert.notEqual(writes[0].id, original.id)
    assert.equal(writes[0].generatedByPlanner, false)
    assert.equal(writes[0].startAt, `${navigationDay}T09:30`)
    assert.deepEqual(data.get(original.id), original)

    const originalCard = page.locator("[data-appointment-card]").filter({hasText: original.title}).filter({hasText: "09:00"})
    await originalCard.locator("[aria-hidden='true']").first().click()
    const resizeHandleEdit = page.getByRole("dialog", {name: "Редактировать запись"})
    await resizeHandleEdit.waitFor()
    assert.equal(writes.length, 1, "Clicking a resize handle without moving must open the editor, not resize the appointment")
    await page.keyboard.press("Escape")
    await resizeHandleEdit.waitFor({state:"hidden"})

    const dragTo = async (day, hour) => {
      const source = page.locator("[data-appointment-card]").filter({hasText: original.title}).filter({hasText: "09:00"})
      // Wait until the closing form has released its backdrop and the
      // reloaded calendar has settled before sending low-level mouse events.
      await source.hover()
      const from = await source.boundingBox()
      const to = await page.locator(`[data-calendar-day="${day}"] [data-calendar-slot="${hour * 60}"]`).boundingBox()
      assert.ok(from && to)
      const grab = from.height / 2
      await page.mouse.move(from.x + from.width / 2, from.y + grab)
      await page.mouse.down()
      await page.mouse.move(to.x + to.width / 2, to.y + grab, {steps: 12})
      const target = await page.evaluate(({x, y}) => document.elementFromPoint(x, y)?.closest("[data-calendar-day]")?.getAttribute("data-calendar-day"), {x: to.x + to.width / 2, y: to.y + grab})
      assert.equal(target, day, "Drag target must be inside the visible day column")
      await page.mouse.up()
      const confirmation = page.getByRole("dialog", {name: "Подтвердить новое время?"})
      try {
        await confirmation.waitFor({timeout: 5000})
      } catch (error) {
        console.error("Drag confirmation missing", {from, to, target, notices: await page.locator('[data-slot="toast"]').allTextContents(), errors})
        throw error
      }
      return confirmation
    }
    rejectMove = true
    const confirmation = await dragTo("2026-12-09", 10)
    await confirmation.getByRole("button", {name: "Подтвердить перенос"}).click()
    await page.getByRole("button", {name: "Подтвердить перенос"}).waitFor()
    assert.equal(writes.length, 2)
    assert.deepEqual(data.get(original.id), original)
    await confirmation.getByRole("button", {name: "Оставить как есть"}).click()
    await confirmation.waitFor({state: "hidden"})
    rejectMove = false
    const success = await dragTo("2026-12-09", 10)
    await success.getByRole("button", {name: "Подтвердить перенос"}).click()
    await success.waitFor({state: "hidden"})
    assert.equal(writes.length, 3)
    assert.equal(data.get(original.id).startAt, "2026-12-09T10:00")
    assert.equal(data.size, 2)

    await page.locator('[data-appointment-card][title^="Проверка копирования · 10:00"]').click()
    const moveSource = page.getByRole("dialog", {name:"Редактировать запись"})
    await moveSource.getByRole("button",{name:"Подобрать время переноса"}).click()
    const moveSearch = page.getByTestId("availability-dialog")
    await moveSearch.waitFor()
    assert.equal(await moveSearch.getByLabel("Длительность свободного окна").isDisabled(),true)
    assert.equal(await moveSearch.getByLabel("Кабинет поиска").count(),0,"A move must keep the original cabinet locked")
    assert.equal(await moveSearch.getByLabel("Пациент поиска").count(),0,"A move must keep the original patient locked")
    assert.match(await moveSearch.innerText(),/Общая запись/)
    await moveSearch.getByTestId("availability-candidate").first().click()
    await moveSearch.getByTestId("availability-slot").click()
    const moveConfirmation = page.getByRole("dialog",{name:"Подтвердить новое время?"})
    await moveConfirmation.waitFor()
    await moveConfirmation.getByRole("button",{name:"Подтвердить перенос"}).click()
    await moveConfirmation.waitFor({state:"hidden"})
    assert.equal(writes.length,4)
    assert.equal(data.get(original.id).startAt,"2026-12-09T09:00")
    await page.getByRole("button",{name:"Новая запись",exact:true}).click()
    const create = page.getByRole("dialog",{name:"Новая запись"})
    await create.waitFor()
    const patientSelect = create.getByRole("combobox",{name:"Пациент записи"})
    await patientSelect.click()
    await page.getByRole("option",{name:"Пациент 3",exact:true}).click()
    await create.getByPlaceholder("Например, планёрка").fill("Отдельная запись пациента 3")
    await create.getByLabel("Начало").fill("15:00")
    await create.getByLabel("Окончание").fill("15:50")
    await create.getByRole("button",{name:"Сохранить",exact:true}).click()
    await create.waitFor({state:"hidden"})
    assert.equal(writes.length,5)
    assert.equal(writes[4].patientNumber,3,"A manually created appointment must keep the selected patient number")
    assert.equal(data.get(writes[4].id).patientNumber,3)

    await page.getByRole("button",{name:"Новая запись",exact:true}).click()
    const additional = page.getByRole("dialog",{name:"Новая запись"})
    await additional.getByRole("button",{name:"Добавить один сеанс"}).click()
    const courseSelect = additional.getByRole("combobox",{name:"Курс пациента"})
    await courseSelect.waitFor()
    await courseSelect.click()
    await page.getByRole("option",{name:/Пациент 3/}).click()
    const procedureSelect = additional.getByRole("combobox",{name:"Процедура для курса"})
    await procedureSelect.click()
    await page.getByRole("option",{name:"Лечебный массаж",exact:true}).click()
    const generatedTitle = additional.getByPlaceholder("Название процедуры")
    assert.equal(await generatedTitle.inputValue(),"Пациент 3 · Лечебный массаж")
    await generatedTitle.fill("Пациент 3 · Массаж — дополнительный")
    await additional.getByLabel("Начало").fill("14:00")
    assert.equal(await additional.getByLabel("Окончание").inputValue(),"14:40","Procedure duration must determine the end time")
    await additional.getByRole("button",{name:"Добавить сеанс в курс"}).click()
    await additional.waitFor({state:"hidden"})
    assert.equal(courseWrites.length,1)
    assert.equal(courseWrites[0].patientNumber,3)
    assert.equal(courseWrites[0].planId,navigationPlanId)
    assert.equal(courseWrites[0].courseId,navigationPatientThreeCourseId)
    assert.equal(courseWrites[0].planDate,undefined,"Course session request resolves planDate from planId and must not trust a client-supplied date")
    assert.equal(courseWrites[0].procedureId,"test-massage")
    assert.equal(courseWrites[0].title,"Пациент 3 · Массаж — дополнительный")
    assert.equal(courseWrites[0].startAt.slice(11),"14:00")
    assert.equal(courseWrites[0].endAt.slice(11),"14:40")
    assert.equal(courseWrites[0].room,"Кабинет 3")
    assert.deepEqual(errors, [])
    console.log("PASS: standalone copy, patient assignment, course-linked additional procedure with editable generated title, preserved source, drag moves and availability search")

    for (const width of [528, 504, 390, 768]) {
      await page.setViewportSize({width, height:900})
      await page.getByRole("button",{name:"Новая запись",exact:true}).click()
      const dialog = page.getByRole("dialog",{name:"Новая запись"})
      await dialog.waitFor()
      const checkLayout = async mode => {
        const metrics = await dialog.evaluate(el => ({
          rect: (() => {const r=el.getBoundingClientRect();return {left:r.left,right:r.right,width:r.width}})(),
          clientWidth:el.clientWidth,scrollWidth:el.scrollWidth,maxWidth:getComputedStyle(el).maxWidth,
          overflowing:[...el.querySelectorAll("*")].filter(node=>node.scrollWidth>node.clientWidth+1).slice(0,8).map(node=>({tag:node.tagName,role:node.getAttribute("role"),className:typeof node.className==="string"?node.className:"",clientWidth:node.clientWidth,scrollWidth:node.scrollWidth,rect:(()=>{const r=node.getBoundingClientRect();return {left:r.left,right:r.right,width:r.width}})()})),
        }))
        assert.ok(metrics.rect.left>=0 && metrics.rect.right<=width+1,`${mode}: dialog must fit ${width}px viewport: ${JSON.stringify(metrics)}`)
        if (width >= 640) assert.equal(metrics.maxWidth,"544px",`${mode}: desktop dialog max width should be 544px: ${JSON.stringify(metrics)}`)
        assert.ok(metrics.scrollWidth<=metrics.clientWidth+1,`${mode}: dialog must not have horizontal scrolling at ${width}px: ${JSON.stringify(metrics)}`)
      }
      await checkLayout("ordinary entry")
      await dialog.getByRole("button",{name:"Добавить один сеанс"}).click()
      const courseSelect = dialog.getByRole("combobox",{name:"Курс пациента"})
      await courseSelect.waitFor()
      const courseLabel = await courseSelect.innerText()
      assert.match(courseLabel,/Пациент 3 · лечение/)
      assert.doesNotMatch(courseLabel,/11111111|курс [0-9a-f-]{8,}/i,"Technical course identifiers must not be shown to users")
      const valueStyle = await courseSelect.locator('[data-slot="select-value"]').evaluate(el => {
        const style = getComputedStyle(el)
        return {minWidth:style.minWidth,overflowX:style.overflowX,textOverflow:style.textOverflow,whiteSpace:style.whiteSpace}
      })
      assert.deepEqual(valueStyle,{minWidth:"0px",overflowX:"hidden",textOverflow:"ellipsis",whiteSpace:"nowrap"})
      const ellipsis = await courseSelect.locator('[data-slot="select-value"]').evaluate(el => {
        const original = el.textContent ?? ""
        el.textContent = `${original} · ${"длинное название курса ".repeat(8)}`
        const result = {clientWidth:el.clientWidth,scrollWidth:el.scrollWidth,textOverflow:getComputedStyle(el).textOverflow}
        el.textContent = original
        return result
      })
      assert.ok(ellipsis.scrollWidth > ellipsis.clientWidth,"Long course labels must actually overflow the value box and be rendered with ellipsis")
      assert.equal(ellipsis.textOverflow,"ellipsis")
      await checkLayout("course session")
      await dialog.getByRole("button",{name:"Закрыть окно"}).click()
      await dialog.waitFor({state:"hidden"})
    }
    assert.deepEqual(errors, [])
    console.log("PASS: appointment dialog fits 528/504/390/768px in both modes; course labels hide UUIDs and use ellipsis without horizontal overflow")
  } finally {
    await page.close()
  }
}

export const verifyStaleCourseIdentityThroughAvailability = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
  const errors = []
  const courseWrites = []
  const staleCourseId = navigationPatientThreeCourseId
  const alternativeCourseId = "33333333-0000-4000-8000-000000000003"
  const source = {
    id:"stale-course-source",title:"Пациент 3 · Навигационный план",description:"",room:"Кабинет 3",color:"teal",
    status:"scheduled",generatedByPlanner:true,manuallyModified:false,patientNumber:3,
    sourcePlanDate:navigationCourseDate,sourcePlanId:navigationPlanId,sourceCourseId:staleCourseId,
    startAt:`${navigationDay}T09:00`,endAt:`${navigationDay}T09:30`,optional:false,
  }
  page.on("pageerror",error=>errors.push(error.message))
  await page.route(url=>url.pathname==="/api/backend/v1/day-plans/courses",route=>route.fulfill({status:200,json:[{
    planId:navigationPlanId,courseId:alternativeCourseId,planDate:navigationCourseDate,planName:"Новый курс того же плана",patientNumber:3,
    arrivalDate:navigationDay,departureDate:"2026-12-31",severity:"medium",
  }]}))
  await page.route(url=>url.pathname==="/api/backend/v1/procedures",route=>route.fulfill({status:200,json:[{
    id:"stale-test-procedure",name:"Лечебный массаж",durationMinutes:30,preparationMinutes:0,isRelaxing:false,isOptional:false,
    minIntervalDays:1,defaultWeeklyCount:7,defaultSessionCount:1,room:"Кабинет 3",
  }]}))
  await page.route("**/api/backend/v1/appointments**",async route=>{
    if(route.request().method()!=="GET") return route.continue()
    return route.fulfill({status:200,json:[source]})
  })
  await page.route(url=>url.pathname==="/api/backend/v1/course-sessions",async route=>{
    courseWrites.push(route.request().postDataJSON())
    return route.fulfill({status:201,json:{id:"unexpected-course-session",...courseWrites.at(-1)}})
  })
  try {
    await page.clock.setFixedTime(new Date("2026-12-07T00:00:00Z"))
    await page.goto(`${base}/?date=${navigationDay}`)
    const staleTab = page.getByRole("tab",{name:"Пациент 3 · курс лечения",exact:true})
    await staleTab.waitFor()
    await staleTab.click()
    await page.getByRole("button",{name:"По кабинетам"}).click()
    const roomGrid = page.getByTestId("weekly-room-grid")
    await roomGrid.waitFor()
    const freeSlot = page.getByRole("button",{name:/Кабинет Кабинет 3, 2026-12-08: свободно/}).first()
    await freeSlot.waitFor()
    await freeSlot.click()
    const search = page.getByTestId("availability-dialog")
    const patientSelect = search.getByLabel("Пациент поиска")
    await patientSelect.waitFor()
    assert.equal(await patientSelect.inputValue(),"3","Room-grid free-slot search must retain the selected patient")
    await search.getByTestId("availability-candidate").first().waitFor()
    const candidate = search.getByTestId("availability-candidate").first()
    const candidateInterval = (await candidate.locator("span").nth(1).innerText()).split("–")
    await candidate.click()
    await search.getByTestId("availability-slot").click()
    const dialog = page.getByRole("dialog",{name:"Новая запись"})
    await dialog.waitFor()
    const courseSelect = dialog.getByRole("combobox",{name:"Курс пациента"})
    await courseSelect.waitFor()
    await dialog.getByText(/Выбранный курс больше недоступен/).waitFor()
    await dialog.getByRole("combobox",{name:"Процедура для курса"}).waitFor()
    assert.equal(await dialog.getByLabel("Начало").inputValue(),candidateInterval[0],"Selecting an availability slot must preserve its start time")
    assert.equal(await dialog.getByLabel("Окончание").inputValue(),candidateInterval[1],"Selecting an availability slot must preserve its end time")
    assert.match(await courseSelect.innerText(),/Выберите пациента и курс/)
    assert.doesNotMatch(await courseSelect.innerText(),/курс 33333333/)
    await courseSelect.click()
    await page.getByRole("option",{name:/Пациент 3 · лечение 08\.12\.2026/}).click()
    assert.match(await courseSelect.innerText(),/Пациент 3 · лечение 08\.12\.2026/)
    const procedureSelect = dialog.getByRole("combobox",{name:"Процедура для курса"})
    await procedureSelect.click()
    await page.getByRole("option",{name:"Лечебный массаж",exact:true}).click()
    const startTime = await dialog.getByLabel("Начало").inputValue()
    const endTime = await dialog.getByLabel("Окончание").inputValue()
    const [hours,minutes] = startTime.split(":").map(Number)
    const expectedEnd = (hours*60+minutes+30)%1440
    assert.equal(endTime,`${String(Math.floor(expectedEnd/60)).padStart(2,"0")}:${String(expectedEnd%60).padStart(2,"0")}`,"Explicitly selecting a course must apply its procedure duration")
    assert.equal(courseWrites.length,0,"A stale course identity must never auto-adopt a replacement course in the same plan")
    await dialog.getByRole("button",{name:"Закрыть окно"}).click()
    await page.getByTestId("availability-open").click()
    const broadSearch = page.getByTestId("availability-dialog")
    assert.equal(await broadSearch.getByLabel("Пациент поиска").inputValue(),"3")
    await broadSearch.getByTestId("availability-candidate").first().waitFor()
    const candidateTexts = await broadSearch.getByTestId("availability-candidate").allInnerTexts()
    const sameDayCandidates = candidateTexts.filter(text=>text.includes("8 дек."))
    assert.ok(sameDayCandidates.every(text=>!/\b09:00\s*[–-]/.test(text)),"Same-course appointment must block patient overlap in every room on the appointment date")
    assert.ok(candidateTexts.some(text=>!text.includes("8 дек.")&&/\b09:00\s*[–-]/.test(text)),"Same-course appointment must not block the same time on unrelated dates")
    assert.deepEqual(errors,[])
    console.log("PASS: room-grid search retains patient/course identity; stale course is fail-closed and same-course overlap is excluded")
  } finally {
    await page.close()
  }
}

export const verifyLegacyPlanOnlyAvailabilityScope = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
  const errors = []
  const legacyPlanId = "44444444-0000-4000-8000-000000000004"
  const otherPlanId = "55555555-0000-4000-8000-000000000005"
  const otherCourseId = "66666666-0000-4000-8000-000000000006"
  const source = {
    id:"smoke-legacy-plan-only-b",title:"SMOKE LEGACY PLAN-ONLY B",description:"",room:"Smoke Room B",color:"teal",
    status:"scheduled",generatedByPlanner:true,manuallyModified:false,patientNumber:7,
    sourcePlanDate:navigationCourseDate,sourcePlanId:legacyPlanId,
    startAt:`${navigationDay}T09:00`,endAt:`${navigationDay}T09:40`,optional:false,
  }
  const otherCourse = {
    id:"smoke-course-a",title:"SMOKE OTHER COURSE A",description:"",room:"Smoke Room A",color:"orange",
    status:"scheduled",generatedByPlanner:true,manuallyModified:false,patientNumber:7,
    sourcePlanDate:navigationCourseDate,sourcePlanId:otherPlanId,sourceCourseId:otherCourseId,
    startAt:`${navigationDay}T10:00`,endAt:`${navigationDay}T10:40`,optional:false,
  }
  page.on("pageerror",error=>errors.push(error.message))
  page.on("console",message=>{if(message.type()==="error") errors.push(message.text())})
  await page.route(url=>url.pathname==="/api/backend/v1/appointments",async route=>{
    if(route.request().method()!=="GET") return route.continue()
    return route.fulfill({status:200,json:[source,otherCourse]})
  })
  try {
    await page.clock.setFixedTime(new Date("2026-12-07T00:00:00Z"))
    await page.goto(`${base}/?date=${navigationDay}`)
    const card = page.locator("[data-appointment-card]").filter({hasText:source.title})
    await card.waitFor()
    await card.click()
    const editor = page.getByRole("dialog",{name:"Редактировать запись"})
    await editor.getByRole("button",{name:"Подобрать время переноса"}).click()
    const dialog = page.getByTestId("availability-dialog")
    await dialog.waitFor()
    await page.locator("#availability-not-before").fill("10:00")
    const candidate = dialog.getByTestId("availability-candidate").filter({hasText:"10:00–10:40"}).first()
    await candidate.waitFor()
    const label = await candidate.getAttribute("aria-label")
    assert.ok(label?.includes("Smoke Room B"),`Legacy plan-only availability must ignore the same patient's other-plan course: ${label}`)
    assert.deepEqual(errors,[])
    console.log("PASS: legacy plan-only availability ignores same-patient appointments in another UUID plan")
  } finally {
    await page.close()
  }
}

export const verifyLiveCourseCreationForm = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
  const errors = []
  page.on("pageerror",error=>errors.push(error.message))
  try {
    await page.goto(`${base}/?date=2026-12-12`)
    await page.getByRole("button",{name:"Новая запись",exact:true}).waitFor()
    await page.getByRole("button",{name:"Новая запись",exact:true}).click()
    const dialog = page.getByRole("dialog",{name:"Новая запись"})
    await dialog.waitFor()
    const modeButton = dialog.getByRole("button",{name:"Дополнительная процедура"})
    await modeButton.waitFor()
    await page.waitForFunction(() => fetch("/api/backend/v1/day-plans/courses").then(response=>response.ok))
    await page.waitForFunction(() => fetch("/api/backend/v1/procedures").then(response=>response.ok))
    await page.waitForFunction(() => {
      const button = [...document.querySelectorAll("button")].find(item=>item.textContent?.includes("Дополнительная процедура"))
      return button && !button.disabled
    })
    const courses = await page.evaluate(() => fetch("/api/backend/v1/day-plans/courses").then(response=>response.json()))
    const procedures = await page.evaluate(() => fetch("/api/backend/v1/procedures").then(response=>response.json()))
    assert.ok(courses.length > 0,"Live API must provide saved patient courses")
    assert.ok(procedures.length > 0,"Live API must provide catalog procedures")
    await modeButton.click()
    await dialog.getByRole("combobox",{name:"Курс пациента"}).waitFor()
    await dialog.getByRole("combobox",{name:"Процедура для курса"}).waitFor()
    const generatedTitle = await dialog.getByPlaceholder("Название процедуры").inputValue()
    const selectedCourse = courses.find(course=>generatedTitle.startsWith(`Пациент ${course.patientNumber} ·`))
    const selectedProcedure = procedures.find(procedure=>generatedTitle.endsWith(procedure.name))
    assert.ok(selectedCourse,"Generated title must include the selected patient")
    assert.ok(selectedProcedure,"Generated title must include the selected catalog procedure")
    const startTime = await dialog.getByLabel("Начало").inputValue()
    const endTime = await dialog.getByLabel("Окончание").inputValue()
    const [hours,minutes] = startTime.split(":").map(Number)
    const expected = (hours*60+minutes+selectedProcedure.durationMinutes+selectedProcedure.preparationMinutes)%1440
    assert.equal(endTime,`${String(Math.floor(expected/60)).padStart(2,"0")}:${String(expected%60).padStart(2,"0")}`)
    await dialog.getByRole("button",{name:"Закрыть окно"}).click()
    await dialog.waitFor({state:"hidden"})
    assert.deepEqual(errors,[])
    console.log("PASS: live course/procedure APIs populate additional-procedure mode; title and duration are generated without saving test data")
  } finally {
    await page.close()
  }
}

export const verifyPdfPaginationAndEmpty = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900},timezoneId:"Asia/Omsk"})
  const errors = []
  const writes = []
  const reads = []
  let snapshotMode = "initial"
  const longDescription = "Подробное описание процедуры с дополнительными инструкциями для пациента и специалиста. ".repeat(8)
  const manyAppointments = Array.from({length:48},(_,index) => {
    const startMinutes = 8*60 + index*15
    const endMinutes = startMinutes + 30
    const formatTime = minutes => `${String(Math.floor(minutes/60)).padStart(2,"0")}:${String(minutes%60).padStart(2,"0")}:00`
    const patientNumber = index%6 + 1
    return {
      id:`pdf-pagination-${index+1}`,
      title:index===0 ? `Пациент ${patientNumber} · ${"Длинное название процедуры ".repeat(5)}` : `Пациент ${patientNumber} · Процедура ${index+1}`,
      description:index===0 ? longDescription : "",
      color:"purple",
      status:index===2 ? "cancelled" : "scheduled",
      patientNumber,
      room:`Кабинет ${index%3+1}`,
      optional:index===3,
      startAt:`2026-12-07T${formatTime(startMinutes)}`,
      endAt:`2026-12-07T${formatTime(endMinutes)}`,
    }
  })

  await page.addInitScript(() => {
    window.print = () => {document.documentElement.dataset.printRequested = "true"}
  })
  page.on("pageerror",error=>errors.push(error.message))
  page.on("request",request=>{
    if(request.url().includes("/api/backend/v1/appointments") && request.method()!=="GET") writes.push(request.method())
  })
  await page.route(url=>url.pathname.endsWith("/api/backend/v1/appointments"),async route=>{
    if(route.request().method()!=="GET") return route.continue()
    const url = new URL(route.request().url())
    reads.push({from:url.searchParams.get("from"),to:url.searchParams.get("to")})
    return route.fulfill({status:200,json:snapshotMode==="multi" ? manyAppointments : []})
  })

  try {
    await page.clock.setFixedTime(new Date("2026-12-07T00:00:00Z"))
    await page.goto(`${base}/?date=2026-12-07`)
    const exportButton = page.getByTestId("calendar-export-pdf")
    await exportButton.waitFor()
    await page.waitForFunction(() => {
      const button = document.querySelector('[data-testid="calendar-export-pdf"]')
      return Boolean(button && !button.disabled)
    })

    snapshotMode = "multi"
    await exportButton.click()
    await page.waitForFunction(() => document.documentElement.dataset.printRequested === "true")
    let report = page.getByTestId("calendar-print-report")
    await report.waitFor({state:"attached"})
    assert.equal(await report.locator("[data-pdf-appointment]").count(),manyAppointments.length)
    assert.match(await report.innerText(),/Длинное название процедуры/)
    assert.match(await report.innerText(),/Подробное описание процедуры/)
    assert.match(await report.innerText(),/Отменена/)
    assert.match(await report.innerText(),/Дополнительная/)
    assert.equal(await report.locator(".print-report-period").innerText(),"07.12.2026 — 13.12.2026")
    await page.emulateMedia({media:"print"})
    assert.equal(await report.evaluate(element=>getComputedStyle(element).display),"block")
    assert.equal(await page.getByTestId("calendar-export-pdf").evaluate(element=>getComputedStyle(element).visibility),"hidden","Calendar controls must not leak into the printed document")
    assert.equal(await report.getAttribute("data-print-view"),"week")
    assert.equal(await report.locator(".print-week-day").count(),7,"Week PDF must render seven separate day sections")
    assert.equal(await report.locator(".print-week-table").count(),1,"Each day with appointments must have its own table")
    assert.equal(await report.locator(".print-week-table tbody tr").count(),manyAppointments.length,"Every appointment must occupy a separate table row")
    for (const heading of ["Время","Пациент","Процедура","Кабинет","Статус"]) {
      await report.locator(".print-week-table thead").getByRole("columnheader",{name:heading,exact:true}).waitFor({state:"attached"})
    }
    assert.equal(await report.locator(".print-week-table thead").evaluate(element=>getComputedStyle(element).display),"table-header-group","Column headers must repeat when a day table continues on the next page")
    const multiPagePdf = await page.pdf({format:"A4",landscape:true,printBackground:true})
    const pageCount = (multiPagePdf.toString("latin1").match(/\/Type\s*\/Page\b/g) ?? []).length
    assert.ok(pageCount>=2,`A long schedule must span multiple PDF pages; got ${pageCount}`)
    assert.deepEqual(reads.at(-1),{from:"2026-12-07",to:"2026-12-14"},"Week export must request the full selected week using an exclusive end date")
    await page.emulateMedia({media:"screen"})
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")))
    await report.waitFor({state:"detached"})

    snapshotMode = "empty"
    await page.goto(`${base}/?date=2026-12-09`)
    await page.waitForFunction(() => {
      const button = document.querySelector('[data-testid="calendar-export-pdf"]')
      return Boolean(button && !button.disabled)
    })
    await page.getByRole("button",{name:"День",exact:true}).click()
    await page.evaluate(() => {delete document.documentElement.dataset.printRequested})
    const exportFinished = page.waitForFunction(() => {
      const button = document.querySelector('[data-testid="calendar-export-pdf"]')
      return Boolean(button && !button.disabled && document.documentElement.dataset.printRequested === "true")
    })
    await page.getByTestId("calendar-export-pdf").click()
    await exportFinished
    report = page.getByTestId("calendar-print-report")
    await report.waitFor({state:"attached"})
    await report.getByText("На выбранный день записей нет.",{exact:true}).waitFor({state:"attached"})
    assert.equal(await report.locator("[data-pdf-appointment]").count(),0)
    assert.match(await report.innerText(),/На выбранный день записей нет/)
    assert.equal(await report.locator(".print-report-period").innerText(),"09.12.2026")
    assert.deepEqual(reads.at(-1),{from:"2026-12-09",to:"2026-12-10"},"Day export must request only the selected calendar day")
    await page.emulateMedia({media:"print"})
    const emptyPdf = await page.pdf({format:"A4",landscape:true,printBackground:true})
    assert.equal((emptyPdf.toString("latin1").match(/\/Type\s*\/Page\b/g) ?? []).length,1,"An empty schedule should still produce one readable PDF page")
    await page.emulateMedia({media:"screen"})
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")))
    await report.waitFor({state:"detached"})
    assert.deepEqual(writes,[],"PDF generation must never mutate appointment records")
    assert.deepEqual(errors,[])
    console.log("PASS: PDF pagination, long text wrapping, cancellation/additional labels, week/day ranges and empty schedule")
  } finally {
    await page.close()
  }
}

export const verifyDayPlanIndexErrorNotification = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:390,height:780}})
  const errors = []
  page.on("pageerror", error => errors.push(error.message))
  await page.route(url => url.pathname === "/api/backend/v1/day-plans/index", route =>
    route.fulfill({status:503,json:{error:"database unavailable"}}),
  )
  try {
    await page.goto(`${base}/?date=${navigationDay}`)
    const notice = page.locator('[data-slot="toast"]').filter({hasText:"Программа временно недоступна"})
    await notice.first().waitFor()
    const message = await notice.first().innerText()
    assert.doesNotMatch(message,/backend|database|503/i,"Internal API details must not be exposed")
    assert.ok((await notice.first().boundingBox()).width <= 390,"The notification must fit a mobile viewport")
    assert.deepEqual(errors,[])
    console.log("PASS: day-plan index failure produces a clear notification without hiding the error")
  } finally {
    await page.close()
  }
}
