// Run after pnpm build, or set CLINIC_TEST_FRONTEND_IMAGE to a built Docker image.
// No production backend or local database is contacted.
import assert from "node:assert/strict"
import {execFileSync, spawn} from "node:child_process"
import {createServer} from "node:net"
import {fileURLToPath} from "node:url"
import {setTimeout as delay} from "node:timers/promises"
import {chromium} from "playwright"
import {courseDate, startCourseFixture} from "./course-notification-fixture.mjs"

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
  searchStatus: "complete", optionalRequestedCount: 2, optionalScheduledCount: 1,
  optionalSkippedCount: 1, warnings: []}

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
    await page.getByRole("button", {name: "Составить курс процедур"}).click()
    const toast = page.locator('[data-slot="toast"][data-type="constraint"]')
    const success = page.locator('[data-slot="toast"][data-type="success"]')
    if (mode === "success") {
      await success.waitFor()
      assert.match(await success.innerText(), /Обязательные сеансы: размещено 2 из 2/)
      assert.match(await success.innerText(), /Дополнительные сеансы: размещено 1, пропущено 1/)
      await page.waitForURL(url => url.pathname === "/")
      assert.deepEqual(requests, ["preview", "save"])
    } else {
      await toast.waitFor()
      const message = await toast.innerText()
      assert.deepEqual(requests, ["preview"])
      if (mode === "exhausted") {
        assert.match(message, /Не найден полный график/)
        assert.match(message, /Невозможность не доказана/)
        assert.equal(await toast.getByText("Продолжить", {exact: true}).count(), 0)
      } else if (mode === "infeasible") {
        assert.match(message, /Полный график невозможен/)
        assert.match(message, /Кабинет вмещает только один сеанс/)
      } else {
        assert.match(message, /Проверьте ограничения курса/)
        if (mode === "confirmation") {
          await toast.locator("button").filter({hasText: "Продолжить"}).click()
          await success.waitFor()
          await page.waitForURL(url => url.pathname === "/")
          assert.deepEqual(requests, ["preview", "save"])
        } else {
          await page.getByRole("spinbutton", {name: "Количество сеансов: Массаж"}).fill("3")
          await toast.waitFor({state: "hidden"})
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
    for (const mode of ["success", "exhausted", "infeasible", "confirmation", "stale"]) {
      await verify(browser, base, mode)
    }
  } finally {
    await browser.close()
  }
} finally {
  if (container) docker("stop", container)
  if (frontend) frontend.kill()
  if (fixture) fixture.close()
}
