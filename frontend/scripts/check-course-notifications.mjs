// Run after pnpm build, or set CLINIC_TEST_FRONTEND_IMAGE to a built Docker image.
// No production backend or local database is contacted.
import assert from "node:assert/strict"
import {execFileSync, spawn} from "node:child_process"
import {createServer} from "node:net"
import {fileURLToPath} from "node:url"
import {setTimeout as delay} from "node:timers/promises"
import {chromium} from "playwright"
import {courseDate, startCourseFixture} from "./course-notification-fixture.mjs"
import {verifyCalendarCourseLink} from "./check-calendar-course-link.mjs"
import {verifyScheduleFeedback, verifyManualAppointmentSelection} from "./check-schedule-feedback.mjs"
import {verifyFrequencyToast} from "./check-frequency-toast.mjs"
import {verifyGenerationGuards} from "./check-generation-guards.mjs"
import {verifyDesktopCalendar, verifyRoomGrid, verifyAvailabilityRecovery, verifyAvailabilitySelectOpensCourseSession, verifyPatientAvailabilityUsesCourseSchedule, verifyOptionalProcedureAvailabilityUsesMandatoryGap, verifyCourseProcedureFrequencyAvailability, verifyAppointmentWrites, verifyStaleCourseIdentityThroughAvailability, verifyLegacyPlanOnlyAvailabilityScope, verifyPdfPaginationAndEmpty, verifyDayPlanIndexErrorNotification} from "./check-desktop-calendar.mjs"
import {verifyCourseIndex} from "./check-course-index.mjs"
import {verifyProcedureCatalogExperience} from "./check-procedure-catalog.mjs"
import {verifyPatientWorkspace} from "./check-patient-workspace.mjs"

const projectRoot = fileURLToPath(new URL("../", import.meta.url))
const docker = (...args) => execFileSync("docker", args, {encoding: "utf8"}).trim()
const image = process.env.CLINIC_TEST_FRONTEND_IMAGE
let fixture, frontend, container

const getPort = async () => {
  const server = createServer()
  await new Promise((resolve, reject) => {
    server.once("error", reject)
    server.listen(0, "127.0.0.1", resolve)
  })
  const port = server.address().port
  await new Promise(resolve => server.close(resolve))
  return port
}

const startFrontend = async () => {
  if (image) {
    const fixturePath = fileURLToPath(new URL("./course-notification-fixture.mjs", import.meta.url))
    container = docker("run", "--detach", "--rm", "--publish", "127.0.0.1::3000",
      "--env", "BACKEND_INTERNAL_URL=http://127.0.0.1:18080",
      "--mount", `type=bind,src=${fixturePath},dst=/tmp/course-fixture.mjs,readonly`,
      "--entrypoint", "sh", image, "-c", "node /tmp/course-fixture.mjs & exec node server.js")
    return "http://" + docker("port", container, "3000/tcp").split("\n")[0]
  }
  fixture = await startCourseFixture()
  const port = await getPort()
  frontend = spawn(process.execPath, [".next/standalone/server.js"], {cwd: projectRoot,
    env: {...process.env, BACKEND_INTERNAL_URL: `http://127.0.0.1:${fixture.address().port}`,
      PORT: String(port), HOSTNAME: "127.0.0.1"}, stdio: "inherit"})
  return `http://127.0.0.1:${port}`
}

const complete = {appointments: [], scheduledCount: 2, unscheduledCount: 0,
  searchStatus: "complete", operation: "replace", snapshotToken: "fixture-snapshot",
  addedCount: 0, preservedCount: 0, removedCount: 0, preservedAppointments: [], removedAppointments: [],
  optionalRequestedCount: 2, optionalScheduledCount: 1, optionalSkippedCount: 1, warnings: []}

const verify = async (browser, base, mode) => {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}})
  const requests = []
  const errors = []
  page.on("pageerror", error => errors.push(error.message))
  await page.route("**/api/backend/v1/schedules/generate", async route => {
    const body = route.request().postDataJSON()
    requests.push(body.preview === true ? "preview" : "save")
    const incomplete = mode === "exhausted" || mode === "infeasible"
    const result = body.preview && incomplete
      ? {...complete, scheduledCount: 1, unscheduledCount: 1, optionalScheduledCount: 0, optionalSkippedCount: 2,
        searchStatus: mode === "infeasible" ? "infeasible" : "search_exhausted",
        ...(mode === "infeasible" ? {infeasibilityProof: "Кабинет вмещает только один сеанс."} : {})}
      : body.preview && ["confirmation", "stale"].includes(mode)
        ? {...complete, warnings: ["Проверьте правила курса."]}
        : complete
    await route.fulfill({status: 200, json: result})
  })
  try {
    await page.goto(base + "/schedule/patients?date=" + courseDate)
    assert.equal(await page.getByRole("button", {name: "Дополнить расписание", exact: true}).count(), 0, "Schedule supplementation must no longer be exposed in the UI")
    await page.getByRole("button", {name: "Составить расписание", exact: true}).click()
    const success = page.locator('[data-slot="toast"][data-type="success"]')
    if (mode === "success") {
      const panel = page.locator('[data-slot="sheet-content"]')
      await panel.getByRole("heading", {name: "Предпросмотр нового расписания"}).waitFor()
      assert.equal(await page.locator('[data-slot="toast"][data-type="constraint"]').count(), 0)
      assert.doesNotMatch(await panel.innerText(), /замечаний:|Отметьте ручные назначения|Переместить/)
      await panel.getByRole("button", {name: "Вернуться к назначениям"}).click()
      await panel.waitFor({state:"hidden"})
      await page.getByRole("button", {name: "Открыть предпросмотр"}).click()
      await page.locator('[data-slot="sheet-content"]').getByRole("button", {name: "Составить расписание"}).click()
      await success.waitFor()
      assert.match(await success.innerText(), /Обязательные сеансы: размещено 2 из 2/)
      assert.match(await success.innerText(), /Дополнительные сеансы: размещено 1, пропущено 1/)
      await page.waitForURL(url => url.pathname === "/")
      assert.deepEqual(requests, ["preview", "save"])
    } else {
      const notice = page.locator('[data-slot="toast"][data-type="constraint"]').filter({hasText: /Не найден полный график|Полный график невозможен|Предпросмотр нового расписания/})
      await notice.waitFor()
      assert.match(await notice.innerText(), /Подробности — в «Проверить предупреждения»/)
      const panel = page.locator('[data-slot="sheet-content"]')
      assert.equal(await panel.count(), 0, "Sidebar must not open automatically")
      const trigger = page.getByRole("button", {name: "Проверить предупреждения 1", exact: true})
      assert.match(await trigger.getAttribute("class"), /bg-amber-50/)
      await notice.locator('button[aria-label="Закрыть уведомление"]').click()
      await trigger.click()
      await panel.waitFor()
      const message = await panel.innerText()
      assert.deepEqual(requests, ["preview"])
      if (mode === "exhausted") {
        assert.match(message, /Не найден полный график/)
        assert.match(message, /Невозможность не доказана/)
        assert.equal(await panel.getByRole("button", {name: "Составить расписание", exact: true}).count(), 0)
      } else if (mode === "infeasible") {
        assert.match(message, /Полный график невозможен/)
        assert.match(message, /Кабинет вмещает только один сеанс/)
      } else {
        assert.match(message, /Предпросмотр нового расписания/)
        if (mode === "confirmation") {
          await panel.getByRole("button", {name: "Составить расписание", exact: true}).click()
          await success.waitFor()
          await page.waitForURL(url => url.pathname === "/")
          assert.deepEqual(requests, ["preview", "save"])
        } else {
          await panel.getByRole("button", {name: "Вернуться к назначениям"}).click()
          await panel.waitFor({state: "hidden"})
          await page.getByRole("spinbutton", {name: "Количество сеансов: Массаж"}).fill("3")
          await page.getByRole("button", {name: "Предпросмотр устарел", exact: true}).click()
          await panel.getByText("Результат расчёта устарел", {exact: true}).waitFor()
          assert.equal(await panel.getByRole("button", {name: "Составить расписание", exact: true}).count(), 0)
          assert.deepEqual(requests, ["preview"])
        }
      }
    }
    assert.deepEqual(errors, [])
    console.log("PASS:", mode)
  } finally {
    await page.close()
  }
}

const verifyAlternatives = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900}})
  try {
    await page.goto(base + "/schedule/patients?date=" + courseDate)
    await page.getByLabel("Степень тяжести: пациент 1").click()
    await page.getByRole("option", {name:"Высокая"}).click()
    const trigger = page.getByRole("button",{name:"Расслабляющие процедуры перед Массаж"})
    await trigger.click()
    await page.getByRole("checkbox",{name:"Бассейн",exact:true}).check()
    await page.getByRole("checkbox",{name:"Ванна",exact:true}).check()
    const saved = page.waitForResponse(res => res.url().includes("/v1/day-plans") && res.request().method()==="PUT" &&
      res.request().postDataJSON().plans[0].procedurePrerequisiteAlternatives?.required?.length===2)
    await page.getByRole("button",{name:"Применить",exact:true}).click()
    assert.ok((await saved).ok())
    assert.match(await trigger.innerText(), /Бассейн или Ванна/)
    await page.reload()
    await trigger.waitFor()
    assert.match(await trigger.innerText(), /Бассейн или Ванна/)
    await trigger.click()
    assert.ok(await page.getByRole("checkbox",{name:"Бассейн",exact:true}).isChecked())
    assert.ok(await page.getByRole("checkbox",{name:"Ванна",exact:true}).isChecked())
    const popup = page.getByRole("dialog", {name:"Подготовка перед Массаж"})
    const light = await popup.evaluate(el => getComputedStyle(el).backgroundColor)
    await page.evaluate(() => document.documentElement.classList.add("dark"))
    await page.emulateMedia({colorScheme:"dark"})
    const dark = await popup.evaluate(el => getComputedStyle(el).backgroundColor)
    assert.notEqual(dark, light, "Popover must use theme tokens")
    await page.getByRole("button",{name:"По каталогу: не требуется",exact:true}).click()
    const selected = page.getByRole("button",{name:"По каталогу: не требуется",exact:true})
    assert.equal(await selected.getAttribute("aria-pressed"),"true")
    assert.ok(await selected.evaluate(el => el.classList.contains("bg-accent") && el.classList.contains("text-accent-foreground")))
    await page.getByRole("button",{name:"Отмена",exact:true}).click()
    assert.match(await trigger.innerText(), /Бассейн или Ванна/)
    await page.evaluate(() => document.documentElement.classList.remove("dark"))
    await page.emulateMedia({colorScheme:"light"})
    console.log("PASS: alternative preparations selected, saved and reloaded")
    console.log("PASS: alternative picker light/dark theme and cancel")

    const verifyRoleGuard = async () => {
      await page.goto(base + "/schedule/procedures?date=" + courseDate)
      let writes = 0
      const countWrite = request => {
        if (request.method()==="PUT" && request.url().includes("/v1/procedures")) writes++
      }
      page.on("request",countWrite)
      try {
        const toggle = page.getByRole("switch",{name:"Расслабляющая процедура: Бассейн",exact:true})
        await toggle.click()
        await page.getByText("Сначала измените список допустимых расслабляющих процедур в назначениях пациента.",{exact:true}).waitFor()
        assert.equal(await toggle.getAttribute("aria-checked"),"true")
        assert.equal(writes,0)
      } finally {
        page.off("request",countWrite)
      }
    }
    await verifyRoleGuard()
    await page.goto(base + "/schedule/patients?date=" + courseDate)
    await trigger.click()
    await page.getByRole("checkbox",{name:"Ванна",exact:true}).uncheck()
    const singleSaved = page.waitForResponse(res => res.url().includes("/v1/day-plans") && res.request().method()==="PUT" &&
      res.request().postDataJSON().plans[0].procedurePrerequisiteOverrides?.required==="pool")
    await page.getByRole("button",{name:"Применить",exact:true}).click()
    assert.ok((await singleSaved).ok())
    await verifyRoleGuard()
    console.log("PASS: linked catalog role changes blocked for alternative and single prerequisites")
  } finally {
    await page.close()
  }
}

try {
  const base = await startFrontend()
  let ready = false
  for (let attempt = 0; attempt < 60; attempt++) {
    try {
      const res = await fetch(base + "/schedule/patients?date=" + courseDate)
      await res.text()
      if (res.ok) {ready = true; break}
    } catch { /* Wait for the isolated server. */ }
    await delay(500)
  }
  assert.ok(ready, "Isolated frontend did not start")
  const browser = await chromium.launch({headless: true,
    ...(process.env.PLAYWRIGHT_CHANNEL ? {channel: process.env.PLAYWRIGHT_CHANNEL} : {})})
  try {
    await verifyCalendarCourseLink(browser, base)
    await verifyCourseIndex(browser, base)
    await verifyPatientWorkspace(browser, base)
    await verifyProcedureCatalogExperience(browser, base)
    await verifyDayPlanIndexErrorNotification(browser, base)
    await verifyDesktopCalendar(browser, base)
    await verifyPdfPaginationAndEmpty(browser, base)
    await verifyRoomGrid(browser, base)
    await verifyAvailabilityRecovery(browser, base)
    await verifyAvailabilitySelectOpensCourseSession(browser, base)
    await verifyPatientAvailabilityUsesCourseSchedule(browser, base)
    await verifyOptionalProcedureAvailabilityUsesMandatoryGap(browser, base)
    await verifyCourseProcedureFrequencyAvailability(browser, base)
    await verifyAppointmentWrites(browser, base)
    await verifyStaleCourseIdentityThroughAvailability(browser, base)
    await verifyLegacyPlanOnlyAvailabilityScope(browser, base)
    await verifyFrequencyToast(browser, base)
    await verifyScheduleFeedback(browser, base)
    await verifyManualAppointmentSelection(browser, base)
    await verifyGenerationGuards(browser, base)
    for (const mode of ["success", "exhausted", "infeasible", "confirmation", "stale"]) {
      await verify(browser, base, mode)
    }
    await verifyAlternatives(browser, base)
  } finally {
    await browser.close()
  }
} finally {
  if (container) docker("stop", container)
  if (frontend) frontend.kill()
  if (fixture) fixture.close()
}
