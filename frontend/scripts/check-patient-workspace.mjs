import assert from "node:assert/strict"

export const verifyPatientWorkspace = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}})
  try {
    await page.goto(base + "/schedule/patients")

    const layout = page.getByTestId("patient-selection-layout")
    const patientList = page.getByTestId("patient-list")
    const workspace = page.getByTestId("patient-workspace")
    await layout.waitFor()
    await patientList.waitFor()
    await workspace.waitFor()
    assert.equal(await page.getByTestId(/^patient-row-/).count(), 4)

    const selectedPatient = page.getByTestId("patient-row-1")
    assert.equal(await selectedPatient.getByRole("button", {name: /^Пациент 1/}).getAttribute("aria-pressed"), "true")
    assert.match(await selectedPatient.innerText(), /1 дек\. — 10 дек\./)
    assert.match(await selectedPatient.innerText(), /4 сеанса/)
    await selectedPatient.getByRole("combobox", {name: "Степень тяжести: пациент 1"}).waitFor()
    await selectedPatient.getByRole("button", {name: "Убрать пациента 1 из рабочего плана"}).waitFor()

    await page.getByRole("heading", {name: "Процедуры пациента 1"}).waitFor()
    await page.getByText("Настройка курса процедур", {exact: true}).waitFor()
    await page.getByText("Период лечения", {exact: true}).waitFor()
    await page.getByRole("button", {name: "Изменить даты поступления и выезда"}).waitFor()
    await page.getByText("Отсутствия пациента", {exact: true}).waitFor()
    await page.getByText("Выберите виды процедур и задайте количество сеансов.", {exact: true}).waitFor()
    const assigned = page.getByTestId("patient-assigned-procedures")
    const unassigned = page.getByTestId("patient-unassigned-procedures")
    await assigned.getByTestId("patient-procedure-required").waitFor()
    await assigned.getByTestId("patient-procedure-extra").waitFor()
    const assignedOptionalCard = assigned.getByTestId("patient-procedure-extra")
    const assignedOptionalBadge = assigned.getByTestId("patient-procedure-optional-extra")
    await assignedOptionalBadge.waitFor()
    assert.equal(await assignedOptionalBadge.textContent(), "доп.")
    assert.match(await assignedOptionalBadge.getAttribute("title"), /только в свободные окна/)
    assert.equal(await assignedOptionalCard.locator("p").count(), 0, "An assigned optional procedure must not add a second-line note")
    const assignedOptionalHeight = await assignedOptionalCard.evaluate(element => element.getBoundingClientRect().height)
    const assignedRequiredHeight = await assigned.getByTestId("patient-procedure-required").evaluate(element => element.getBoundingClientRect().height)
    assert.ok(Math.abs(assignedOptionalHeight - assignedRequiredHeight) <= 1, "The optional marker must not increase an assigned procedure card's height")
    await unassigned.getByTestId("patient-procedure-pool").waitFor()
    assert.equal(await assigned.getByTestId("patient-procedure-required").count(), 1)
    assert.equal(await unassigned.getByTestId("patient-procedure-required").count(), 0)
    await page.getByRole("spinbutton", {name: "Количество сеансов: Массаж"}).waitFor()

    await unassigned.getByRole("switch", {name: "Процедура: Бассейн"}).click()
    await assigned.getByTestId("patient-procedure-pool").waitFor()
    assert.equal(await unassigned.getByTestId("patient-procedure-pool").count(), 0)
    await assigned.getByRole("spinbutton", {name: "Количество сеансов: Бассейн"}).fill("3")
    await assigned.getByRole("spinbutton", {name: "Количество сеансов: Бассейн"}).fill("2")
    await assigned.getByRole("switch", {name: "Процедура: Бассейн"}).click()
    await unassigned.getByTestId("patient-procedure-pool").waitFor()
    assert.equal(await assigned.getByTestId("patient-procedure-pool").count(), 0)

    await assigned.getByRole("switch", {name: "Процедура: Ароматерапия"}).click()
    await unassigned.getByTestId("patient-procedure-extra").waitFor()
    const unassignedOptionalCard = unassigned.getByTestId("patient-procedure-extra")
    const unassignedOptionalBadge = unassigned.getByTestId("patient-procedure-optional-extra")
    await unassignedOptionalBadge.waitFor()
    assert.equal(await unassignedOptionalCard.locator("p").count(), 0, "An unassigned optional procedure must not add a second-line note")
    const unassignedOptionalHeight = await unassignedOptionalCard.evaluate(element => element.getBoundingClientRect().height)
    const unassignedRegularHeight = await unassigned.getByTestId("patient-procedure-pool").evaluate(element => element.getBoundingClientRect().height)
    assert.ok(Math.abs(unassignedOptionalHeight - unassignedRegularHeight) <= 1, "The optional marker must not increase an unassigned procedure card's height")
    await unassigned.getByRole("switch", {name: "Процедура: Ароматерапия"}).click()
    await assigned.getByTestId("patient-procedure-extra").waitFor()
    await assigned.getByTestId("patient-procedure-optional-extra").waitFor()

    await page.getByRole("button", {name: /^Пациент 2/}).click()
    await page.getByRole("heading", {name: "Процедуры пациента 2"}).waitFor()
    assert.equal(await page.getByTestId("patient-row-2").getByRole("button", {name: /^Пациент 2/}).getAttribute("aria-pressed"), "true")

    await page.setViewportSize({width: 390, height: 780})
    const mobile = await page.evaluate(() => ({
      viewportWidth: document.documentElement.clientWidth,
      viewportHeight: document.documentElement.clientHeight,
      documentWidth: document.documentElement.scrollWidth,
      documentHeight: document.documentElement.scrollHeight,
      listWidth: document.querySelector('[data-testid="patient-list"]')?.getBoundingClientRect().width ?? 0,
      workspaceWidth: document.querySelector('[data-testid="patient-workspace"]')?.getBoundingClientRect().width ?? 0,
    }))
    assert.ok(mobile.listWidth > 0 && mobile.workspaceWidth > 0, "Both patient panels must remain available on mobile")
    assert.ok(mobile.documentWidth <= mobile.viewportWidth, `The patient screen must not overflow horizontally on mobile (${mobile.documentWidth} > ${mobile.viewportWidth})`)
    assert.ok(mobile.documentHeight > mobile.viewportHeight, "The stacked patient panels must remain reachable through page scrolling on mobile")
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
    assert.ok(await page.getByTestId("patient-workspace").isVisible(), "The patient workspace must remain reachable after scrolling on mobile")

    assert.deepEqual(await page.locator("body").evaluate(() => [...document.querySelectorAll("[data-testid^='patient-row-']")].map(row => row.scrollWidth <= row.clientWidth)), [true, true, true, true])
    console.log("PASS: patient workspace hierarchy, patient list rows, selection, treatment dates and mobile layout")
  } finally {
    await page.close()
  }
}
