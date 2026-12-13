import assert from "node:assert/strict"
import {courseDate, navigationPlanId} from "./course-notification-fixture.mjs"

export async function verifyCourseIndex(browser, base) {
    const page = await browser.newPage({viewport:{width:1707,height:864}})
    const errors = []
    page.on("pageerror",error=>errors.push(error.message))
    try {
        await page.goto(base+"/schedule/procedures?date="+courseDate+"&planId="+navigationPlanId)
        const catalog = page.getByRole("region",{name:"Каталог процедур"})
        const row = catalog.locator("article").first()
        await row.waitFor()
        for (const width of [1707,1440,1280,1024]) {
            await page.setViewportSize({width,height:864})
            const layout = await row.evaluate(element=>{
                const header = element.closest('[aria-label="Каталог процедур"]').querySelector('div[style*="grid-template-columns"]')
                const style = getComputedStyle(element)
                return {display:style.display, columns:style.gridTemplateColumns, headerColumns:getComputedStyle(header).gridTemplateColumns, count:element.children.length,
                    headerWidth:header.getBoundingClientRect().width, rowWidth:element.getBoundingClientRect().width}
            })
            assert.equal(layout.display,"grid")
            assert.equal(layout.count,10)
            assert.equal(layout.columns.split(" ").length,10)
            assert.equal(layout.columns,layout.headerColumns)
            assert.equal(layout.rowWidth,layout.headerWidth)
        }
        await page.setViewportSize({width:1440,height:900})
        await page.goto(base+"/schedule/patients?date="+courseDate+"&planId="+navigationPlanId)
        await page.waitForURL(url=>url.pathname==="/schedule/patients"&&!url.searchParams.has("date")&&!url.searchParams.has("planId"))
        await page.getByRole("heading",{name:"Курсы процедур"}).waitFor()
        await page.getByText("Рабочий план",{exact:true}).waitFor()
        await page.getByRole("complementary",{name:"Список пациентов"}).getByText("4 в списке",{exact:true}).waitFor()
        assert.equal(await page.getByRole("button",{name:"Все планы лечения"}).count(),0)
        assert.equal(await page.getByText("Дата плана",{exact:true}).count(),0)
        assert.equal(await page.getByRole("dialog",{name:"Планы лечения"}).count(),0)
        assert.deepEqual(errors,[])
        console.log("PASS: procedure catalog grid at 1707/1440/1280/1024 px; one active workspace with no plan index or date selector")
    } finally {await page.close()}
}
