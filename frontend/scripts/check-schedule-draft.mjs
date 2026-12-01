import assert from "node:assert/strict"
import {draftCourseDate} from "./course-notification-fixture.mjs"

export const verifyScheduleDraft = async (browser, base) => {
  const page = await browser.newPage({viewport:{width:1440,height:900}})
  const errors = [], writes = [], ordinaryWrites = []
  page.on("pageerror",error=>errors.push(error.message))
  page.on("request",request=>{
    const url = new URL(request.url())
    if (request.method() === "GET") return
    if (url.pathname.includes("/v1/schedule-drafts") || url.pathname.endsWith("/v1/schedules/generate")) writes.push({path:url.pathname,body:request.postDataJSON()})
    if (url.pathname.includes("/v1/appointments")) ordinaryWrites.push(url.pathname)
  })
  const loadPublished = async () => {
    const response = await page.request.get(base+"/api/backend/v1/appointments?from=2027-01-04&to=2027-01-11")
    assert.ok(response.ok())
    return await response.json()
  }
  const remainder = count => page.getByRole("heading",{name:"Осталось разместить · "+count,exact:true})
  const waitReady = async count => {
    await remainder(count).waitFor()
    await page.waitForFunction(()=>!Array.from(document.querySelectorAll("button")).find(el=>el.textContent==="Сохранить расписание")?.disabled)
  }
  const openDraft = async () => {
    await page.goto(base+"/schedule/patients?date="+draftCourseDate)
    await page.getByRole("button",{name:"Составить курс процедур",exact:true}).click()
    const notice=page.locator('[data-slot="toast"][data-type="constraint"]')
    await notice.waitFor()
    await notice.locator('button[aria-label="Закрыть уведомление"]').click()
    await page.getByRole("button",{name:/Проверить предупреждения/}).click()
    const panel=page.locator('[data-slot="sheet-content"]')
    await panel.getByRole("button",{name:"Редактировать расписание вручную",exact:true}).click()
    await page.waitForURL(url=>url.pathname==="/schedule/draft")
    await waitReady(1)
  }
  const chooseRemainder = async () => {
    await page.getByRole("button",{name:"Выбрать время",exact:true}).click()
    return page.getByRole("dialog",{name:"Разместить обязательный сеанс"})
  }
  const confirmDialog = async (name) => {
    await page.getByRole("button",{name:"Сохранить расписание",exact:true}).click()
    const dialog=page.getByRole("dialog",{name})
    await dialog.waitFor()
    return dialog
  }
  try {
    const before = await loadPublished()
    await openDraft()
    assert.deepEqual(writes.map(item=>item.body.preview===true?"preview":item.body.draft?"draft":"other"),["preview","draft"])
    assert.equal(writes[1].body.draft.placements.length,2)
    assert.equal(writes[1].body.draft.placements.some(item=>item.procedureId==="extra"),false)
    assert.deepEqual(await loadPublished(),before)
    assert.equal(await page.getByRole("button",{name:"Очистить расписание",exact:true}).count(),0)
    assert.equal(await page.getByRole("button",{name:"Новая запись",exact:true}).count(),0)
    // Protected and external records are visible in a crowded group, but the
    // ordinary edit/create buttons are not available in a draft.
    const cluster=page.locator("[data-appointment-cluster]").first()
    await cluster.click()
    const group=page.getByRole("dialog",{name:"Сеансы в группе"})
    await group.waitFor()
    assert.match(await group.innerText(),/Только просмотр/)
    assert.equal(await group.getByRole("button",{name:/^Перетащить/}).count(),0)
    assert.equal(await group.getByRole("button",{name:"Новая отдельная запись"}).count(),0)
    await group.getByRole("button",{name:"Закрыть список"}).click()

    let dialog=await chooseRemainder()
    await dialog.getByLabel("Время начала сеанса").fill("03:00")
    await dialog.getByRole("button",{name:"Разместить",exact:true}).click()
    await page.getByText("Организация в это время не принимает",{exact:true}).waitFor()
    await dialog.getByRole("button",{name:"Отмена",exact:true}).click()
    await remainder(1).waitFor()
    assert.deepEqual(await loadPublished(),before)
    // Native drag uses the actual calendar geometry, not an arbitrary time.
    const card=page.locator("[data-draft-remainder]").first()
    const slot=page.locator('[data-calendar-day="2027-01-06"] [data-calendar-slot="660"]')
    await card.dragTo(slot,{sourcePosition:{x:10,y:12},targetPosition:{x:10,y:4}})
    await waitReady(0)
    const placement=writes.find(item=>item.body.action==="place" && item.body.startAt!=="2027-01-04T03:00")
    assert.equal(placement.body.startAt,"2027-01-06T11:00")
    await page.getByText(/Дополнительные: размещено 1, пропущено 0/).waitFor()
    assert.deepEqual(await loadPublished(),before)
    // A lost response after a successful move must reload the authoritative
    // revision, not send a duplicate mutation.
    const session=page.locator('[data-calendar-day="2027-01-05"] [data-appointment-card]').filter({hasText:"Массаж"})
    await session.click()
    dialog=page.getByRole("dialog",{name:"Перенести сеанс"})
    await dialog.getByLabel("Время начала сеанса").fill("10:10")
    await page.route("**/api/backend/v1/schedule-drafts/edit",async route=>{
      const response=await route.fetch()
      assert.equal(response.status(),200)
      await route.abort("failed")
    },{times:1})
    await dialog.getByRole("button",{name:"Перенести",exact:true}).click()
    await page.getByText("Ответ на изменение не получен",{exact:true}).waitFor()
    await waitReady(0)
    await session.filter({hasText:"10:10"}).waitFor()
    assert.equal(writes.filter(item=>item.body.action==="move").length,1)
    await page.reload()
    await waitReady(0)
    await session.filter({hasText:"10:10"}).waitFor()
    await page.getByRole("link",{name:"В календарь",exact:true}).click()
    await page.waitForURL(url=>url.pathname==="/")
    const resume=page.getByRole("link",{name:"Продолжить редактирование черновика",exact:true})
    await resume.waitFor()
    assert.deepEqual(await loadPublished(),before)
    await resume.click()
    await page.waitForURL(url=>url.pathname==="/schedule/draft")
    await waitReady(0)
    // Remove a placed session on mobile, then verify the exact-time fallback
    // and both theme tokens without any published-calendar mutation.
    await session.click()
    dialog=page.getByRole("dialog",{name:"Перенести сеанс"})
    await dialog.getByRole("button",{name:"Вернуть в обязательный остаток",exact:true}).click()
    await waitReady(1)
    await page.setViewportSize({width:390,height:844})
    await page.evaluate(()=>document.documentElement.classList.add("dark"))
    await page.emulateMedia({colorScheme:"dark"})
    dialog=await chooseRemainder()
    await dialog.getByLabel("Дата сеанса").fill("2027-01-07")
    await dialog.getByLabel("Время начала сеанса").fill("11:00")
    await dialog.getByRole("button",{name:"Отмена",exact:true}).click()
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1),"mobile draft must not overflow the page horizontally")
    const incomplete=await confirmDialog("Сохранить неполное расписание?")
    assert.match(await incomplete.innerText(),/размещено 3 из 4.*Осталось 1/)
    await incomplete.getByRole("button",{name:"Вернуться",exact:true}).click()
    assert.equal(writes.filter(item=>item.path.endsWith("/publish")).length,0)
    assert.deepEqual(await loadPublished(),before)
    const confirm=await confirmDialog("Сохранить неполное расписание?")
    await confirm.getByRole("button",{name:"Подтвердить неполное сохранение",exact:true}).click()
    await page.waitForURL(url=>url.pathname==="/")
    await page.getByText("Сохранённое неполное расписание · 1",{exact:true}).waitFor()
    assert.equal(writes.find(item=>item.path.endsWith("/publish")).body.confirmIncomplete,true)
    assert.equal(await resume.count(),0)
    assert.notDeepEqual(await loadPublished(),before)
    // Stale data must disable publication but leave explicit discard available.
    await page.setViewportSize({width:1440,height:900})
    await page.evaluate(()=>document.documentElement.classList.remove("dark"))
    await page.emulateMedia({colorScheme:"light"})
    await openDraft()
    const published = await loadPublished()
    await page.route("**/api/backend/v1/schedule-drafts?date="+draftCourseDate,async route=>{
      const response=await route.fetch()
      await route.fulfill({status:200,json:{...await response.json(),stale:true}})
    })
    await page.reload()
    await page.getByText("Черновик устарел",{exact:true}).waitFor()
    assert.ok(await page.getByRole("button",{name:"Сохранить расписание",exact:true}).isDisabled())
    assert.ok(await page.getByRole("button",{name:"Выбрать время",exact:true}).isDisabled())
    await page.getByRole("button",{name:"Отменить черновик",exact:true}).click()
    await page.getByRole("dialog",{name:"Отменить черновик?"}).getByRole("button",{name:"Удалить черновик",exact:true}).click()
    await page.waitForURL(url=>url.pathname==="/")
    assert.deepEqual(await loadPublished(),published)
    assert.equal(ordinaryWrites.length,0)
    assert.deepEqual(errors,[])
    console.log("PASS: draft sidebar, protected cluster, invalid placement, native drop, optional completion, network recovery, reload/resume, mobile/dark, explicit partial publish and stale discard")
  } finally {await page.close()}
}
