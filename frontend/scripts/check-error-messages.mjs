// Plain-language mapping regression. Node 22+ supports TS type stripping.
import assert from "node:assert/strict"
import {register} from "node:module"

register("./resolve-typescript-test-imports.mjs", import.meta.url)
const {explainApiError} = await import("../src/shared/api/error-messages.ts")

const cases = [
  [{status:409, reason:"procedure is used in one or more patient plans", path:"/v1/procedures/1",method:"DELETE"}, "Процедуру пока нельзя удалить"],
  [{status:409, reason:"patient plan changed; reload before saving",path:"/v1/day-plans",method:"PUT"}, "Данные изменились в другом окне"],
  [{status:409, reason:"procedure cannot repeat before its minimum interval",path:"/v1/appointments/1",method:"PUT"}, "Эту процедуру пока нельзя повторить"],
  [{status:409, reason:"appointment time is already occupied",path:"/v1/appointments/1",method:"PUT"}, "Выбранное время занято"],
  [{status:422, reason:"appointment is outside patient treatment period",path:"/v1/appointments/1",method:"PUT"}, "Дата вне срока пребывания"],
  [{status:422, reason:"some procedures do not fit",path:"/v1/schedules/generate",method:"POST",unscheduledCount:2}, "Не удалось составить полный график"],
  [{status:422, reason:"some procedures do not fit",path:"/v1/schedules/generate",method:"POST",searchStatus:"search_exhausted",unscheduledCount:2}, "Не найден полный график"],
  [{status:422, reason:"some procedures do not fit",path:"/v1/schedules/generate",method:"POST",searchStatus:"infeasible",infeasibilityProof:"Кабинет вмещает только три сеанса.",unscheduledCount:1}, "Полный график невозможен"],
  [{status:409, reason:"optional session outside mandatory gap",path:"/v1/appointments/1",method:"PUT"}, "Дополнительная процедура вне свободного окна"],
  [{status:409, reason:"protected session conflicts with current course assignments",path:"/v1/schedules/generate",method:"POST"}, "Конфликт с защищённым сеансом"],
  [{status:409, reason:"protected sessions prevent changing procedure classification",path:"/v1/procedures",method:"PUT"}, "Нельзя изменить тип защищённой процедуры"],
  [{status:400, reason:"linked procedure sessions must remain mandatory",path:"/v1/procedures",method:"PUT"}, "Связанные процедуры обязательны"],
  [{status:400, reason:"invalid procedure",path:"/v1/procedures",method:"PUT"}, "Проверьте данные процедуры"],
  [{status:503, reason:"database unavailable",path:"/v1/appointments",method:"GET"}, "Программа временно недоступна"],
  [{status:200, reason:"invalid response body",path:"/v1/appointments",method:"GET"}, "Не удалось прочитать полученные данные"],
  [{path:"/v1/appointments",method:"GET"}, "Не удалось связаться с программой"],
  [{status:409, reason:"course appointment duration must match catalog: 40 minutes including preparation",path:"/v1/appointments/1",method:"PUT"}, "Длительность не соответствует каталогу"],
  [{status:409, reason:"course appointment room must match catalog or existing booking",path:"/v1/appointments/1",method:"PUT"}, "Кабинет не соответствует назначению"],
  [{status:409, reason:"course appointment start must match calendar time step",path:"/v1/appointments/1",method:"PUT"}, "Начало сеанса не соответствует шагу календаря"],
  [{status:409, reason:"protected optional session does not fit new mandatory schedule",path:"/v1/schedules/generate",method:"POST"}, "Защищённая дополнительная процедура больше не помещается"],
  [{status:400, reason:"invalid request body",path:"/v1/day-plans",method:"PUT"}, "Сервер не принял формат данных"],
  [{status:400, reason:"invalid request body",path:"/v1/course-sessions",method:"POST"}, "Сервер не поддерживает формат сеанса"],
  [{status:400, reason:"linked procedures must preserve their relaxing or non-relaxing role",path:"/v1/procedures",method:"PUT"}, "Процедура участвует в обязательной подготовке"],
  [{status:400, reason:"invalid procedure prerequisite alternatives",path:"/v1/day-plans",method:"PUT"}, "Проверьте альтернативную подготовку"],
  [{status:422, reason:"prerequisite alternatives must be mandatory relaxing procedures",path:"/v1/day-plans",method:"PUT"}, "Проверьте альтернативную подготовку"],
  [{status:422, reason:"invalid treatment period",path:"/v1/schedules/generate",method:"POST"}, "Некорректный период лечения"],
  [{status:400, reason:"invalid day plan",path:"/v1/day-plans/active",method:"PUT"}, "Не удалось сохранить рабочий план"],
  [{status:400, reason:"patient 6 stayDays does not match the date range",path:"/v1/day-plans/active",method:"PUT"}, "Некорректный период лечения"],
  [{status:422, reason:'patient 3 needs at least 5 sessions of relaxing procedure "Бассейн"',path:"/v1/schedules/generate",method:"POST"}, "Недостаточно расслабляющих сеансов"],
  [{status:422, reason:"patient 54 has additional sessions for procedures removed from the course; keep those procedures or cancel the additional sessions first",path:"/v1/day-plans/active",method:"PUT"}, "Процедура используется дополнительным сеансом"],
  [{status:400, reason:"unexpected validation",path:"/v1/schedules/generate",method:"POST"}, "Не удалось проверить расписание"],
  [{status:422, reason:"optional session outside mandatory gap: patient 3, procedure at 2026-12-14 11:30",path:"/v1/course-sessions",method:"POST"}, "Дополнительная процедура вне свободного промежутка"],
  [{status:503, reason:"hybrid schedule optimizer is busy",path:"/v1/schedules/generate",method:"POST"}, "Расчёт уже выполняется"],
  [{status:503, reason:"hybrid schedule optimizer is unavailable",path:"/v1/schedules/supplement",method:"POST"}, "Оптимизатор временно недоступен"],
  [{status:409, reason:"schedule changed after preview; review a fresh preview before applying",path:"/v1/schedules/generate",method:"POST"}, "Предпросмотр устарел"],
]

for (const [request, title] of cases) {
  const notice = explainApiError(request)
  assert.equal(notice.title, title)
  assert.ok(notice.description.length > 12)
  assert.ok(!notice.description.includes("HTTP") && !notice.description.includes("backend"))
}
console.log(`OK: ${cases.length} API errors have clear Russian-language messages`)
const exhausted = explainApiError(cases[6][0])
assert.match(exhausted.description, /Невозможность не доказана/)
assert.match(explainApiError(cases[7][0]).description, /Кабинет вмещает только три сеанса/)
assert.match(explainApiError(cases.find(([request]) => request.reason?.startsWith("patient 6"))[0]).description, /Пациент № 6/)
assert.match(explainApiError(cases.find(([request]) => request.reason?.startsWith("patient 3"))[0]).description, /Пациент № 3.*Бассейн.*5 сеансов/)
