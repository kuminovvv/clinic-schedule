import assert from "node:assert/strict"

export const verifyProcedureCatalogExperience = async (browser, base) => {
  const page = await browser.newPage({viewport: {width: 390, height: 780}})
  const catalogWrites = []
  page.on("request", request => {
    if (request.method() === "PUT" && request.url().includes("/v1/procedures")) catalogWrites.push(request.url())
  })
  try {
    await page.goto(base + "/schedule/procedures")
    await page.getByRole("heading", {name: "Каталог процедур", exact: true}).waitFor()

    const rows = page.locator("[data-procedure-row]")
    const names = async () => rows.locator('input[aria-label="Название процедуры"]').evaluateAll(inputs => inputs.map(input => input.value))
    assert.equal(await rows.count(), 4, "All catalog procedures must be visible initially")
    assert.equal(await page.getByText("Перед сеансом", {exact: true}).count(), 0, "Removed prerequisite default must not reappear in the catalog")
    await page.getByRole("switch", {name: "Расслабляющая процедура: Бассейн"}).waitFor()
    await page.getByRole("switch", {name: "Дополнительная процедура: Ароматерапия"}).waitFor()

    const header = page.getByTestId("procedure-catalog-header")
    assert.equal(await header.evaluate(element => getComputedStyle(element).position), "sticky", "Catalog column headings must remain pinned above the list")
    const firstCell = rows.first().locator(":scope > div").first()
    assert.equal(await firstCell.evaluate(element => getComputedStyle(element).position), "sticky", "Procedure names must remain visible while horizontally scrolling on narrow screens")
    const scrollArea = page.getByTestId("procedure-catalog-scroll")
    const initialScroll = await scrollArea.evaluate(element => ({
      clientWidth: element.clientWidth,
      scrollWidth: element.scrollWidth,
      clientHeight: element.clientHeight,
      scrollHeight: element.scrollHeight,
      overflowX: getComputedStyle(element).overflowX,
      overflowY: getComputedStyle(element).overflowY,
    }))
    assert.ok(initialScroll.scrollWidth > initialScroll.clientWidth, "The catalog must scroll horizontally when all columns do not fit")
    assert.ok(initialScroll.scrollHeight > initialScroll.clientHeight, "The catalog rows must scroll vertically inside the table area")
    assert.equal(initialScroll.overflowX, "auto")
    assert.equal(initialScroll.overflowY, "auto")
    const initialHeaderTop = await header.evaluate(element => element.getBoundingClientRect().top)
    const initialFirstCellLeft = await firstCell.evaluate(element => element.getBoundingClientRect().left)
    await scrollArea.evaluate(element => { element.scrollLeft = 180 })
    const horizontalPosition = await scrollArea.evaluate(element => element.scrollLeft)
    assert.ok(horizontalPosition > 0, "Horizontal scrolling must reveal the remaining columns")
    const horizontalFirstCellLeft = await firstCell.evaluate(element => element.getBoundingClientRect().left)
    assert.ok(Math.abs(horizontalFirstCellLeft - initialFirstCellLeft) < 2, `The procedure name must remain visible during horizontal scrolling (before=${initialFirstCellLeft}, after=${horizontalFirstCellLeft})`)
    await scrollArea.evaluate(element => { element.scrollTop = element.scrollHeight })
    const scrolled = await scrollArea.evaluate(element => ({scrollTop: element.scrollTop, pageScrollY: window.scrollY}))
    assert.ok(scrolled.scrollTop > 0, "Vertical scrolling must move the rows inside the catalog")
    assert.equal(scrolled.pageScrollY, 0, "The page itself must not move while the catalog scrolls")
    const stickyHeaderTop = await header.evaluate(element => element.getBoundingClientRect().top)
    assert.ok(Math.abs(stickyHeaderTop - initialHeaderTop) < 2, `The column header must remain visible during vertical scrolling (before=${initialHeaderTop}, after=${stickyHeaderTop})`)
    for (const label of ["Длительность, мин.", "Подготовка, мин.", "Перерыв, дней", "Макс. в неделю", "Сеансов на курс", "Кабинет", "Расслабляющая", "Дополнительная"]) {
      await page.getByRole("button", {name: `Пояснение: ${label}`, exact: true}).waitFor()
    }
    for (const columnIndex of [7, 8]) {
      const headerCell = header.locator(":scope > *").nth(columnIndex)
      const rowCell = rows.first().locator(":scope > *").nth(columnIndex)
      const [headerBox, rowBox] = await Promise.all([headerCell.boundingBox(), rowCell.boundingBox()])
      assert.ok(headerBox && rowBox, "Each property header and switch cell must be rendered")
      assert.ok(Math.abs(headerBox.x - rowBox.x) < 2, `Property column ${columnIndex} must align with its row cell`)
    }

    const search = page.getByRole("searchbox", {name: "Поиск процедур"})
    await search.fill("массаж")
    assert.deepEqual(await names(), ["Массаж"], "Search must ignore case and match procedure names")
    await search.fill("required")
    assert.deepEqual(await names(), ["Массаж"], "Search must also match the configured room")
    await search.fill("ничего нет")
    await page.getByTestId("procedure-catalog-no-results").waitFor()
    await page.getByRole("button", {name: "Сбросить поиск и фильтры", exact: true}).last().click()
    assert.equal(await rows.count(), 4, "Reset from an empty result must restore the full catalog")

    const filters = page.getByRole("group", {name: "Фильтр процедур"})
    await filters.getByRole("button", {name: /Расслабляющие/}).click()
    assert.deepEqual((await names()).sort(), ["Бассейн", "Ванна"].sort(), "Relaxing filter must only show relaxing procedures")
    await filters.getByRole("button", {name: /Дополнительные/}).click()
    assert.deepEqual(await names(), ["Ароматерапия"], "Optional filter must only show additional procedures")
    await filters.getByRole("button", {name: /Все/}).click()
    assert.equal(await rows.count(), 4, "All filter must restore every procedure")

    await page.setViewportSize({width: 1440, height: 900})
    const desktopScroll = await scrollArea.evaluate(element => ({clientWidth: element.clientWidth, scrollWidth: element.scrollWidth, clientHeight: element.clientHeight}))
    assert.ok(desktopScroll.clientHeight > 0, "The desktop catalog must retain a usable table viewport")
    assert.equal(desktopScroll.scrollWidth, desktopScroll.clientWidth, "The full catalog must fit without horizontal scrolling on a wide desktop")

    assert.deepEqual(catalogWrites, [], "Searching and filtering must not write or alter catalog data")
    console.log("PASS: procedure catalog search, filters, separate property columns and mobile navigation")
  } finally {
    await page.close()
  }
}
