import type {ApiFailure, UserErrorMessage} from "./error-messages"

export const explainDraftError = (failure: ApiFailure): UserErrorMessage | undefined => {
  const {status, reason = "", path} = failure
  const message = reason.toLowerCase()
  const isDraft = path.startsWith("/v1/schedule-drafts")
  if (status === 409 && message.includes("schedule draft already exists")) {
    return {type: "warning", title: "У этого курса уже есть черновик", description: "Продолжите редактирование существующего черновика из календаря. Он не был перезаписан."}
  }
  if (status === 409 && message.includes("schedule draft basis changed")) {
    return {type: "warning", title: "Исходные данные изменились", description: "Черновик или предварительный расчёт устарел. Проверьте назначения и занятость; устаревший черновик можно отменить и рассчитать снова."}
  }
  if (!isDraft) return undefined
  if (status === 409 && message.includes("incomplete draft requires explicit confirmation")) {
    return {type: "warning", title: "График неполный", description: "Проверьте фактический остаток обязательных сеансов и подтвердите сохранение неполного расписания."}
  }
  if (status === 409 && message.includes("draft changed concurrently")) {
    return {type: "warning", title: "Черновик изменился в другом окне", description: "Проверьте последнюю сохранённую версию перед следующим действием."}
  }
  if (status !== 422) return undefined
  const warning = (title: string, description: string): UserErrorMessage => ({type: "warning", title, description})
  const weekly = reason.match(/procedure "([^"]+)" exceeds (\d+) sessions in seven days/i)
  if (weekly) return warning("Нарушен недельный лимит", `«${weekly[1]}»: максимум ${weekly[2]} сеанс. за любые 7 последовательных дней. Выберите другой день.`)
  const interval = reason.match(/procedure "([^"]+)" requires (\d+) full days between starts/i)
  if (interval) return warning(Number(interval[2]) === 0 ? "Не более одного сеанса в день" : "Не соблюдён интервал между сеансами",
    Number(interval[2]) === 0 ? `«${interval[1]}»: выберите другой день.` : `«${interval[1]}»: между сеансами должно быть не менее ${interval[2]} полных дней.`)
  if (message.includes("patient is absent")) return warning("Пациент отсутствует", "Выберите день без отсутствия в пределах срока лечения.")
  if (message.includes("outside patient treatment period")) return warning("Дата вне срока пребывания", "Выберите день в пределах индивидуального срока лечения.")
  if (message.includes("outside organization hours") || message.includes("overlaps a closure")) return warning("Организация в это время не принимает", "Выберите рабочее время без перерыва.")
  if (message.includes("calendar time step")) return warning("Начало не соответствует шагу календаря", "Выберите допустимое время начала процедуры.")
  if (message.includes("overlaps a calendar blocking event")) return warning("Время заблокировано в календаре", "Выберите другой свободный промежуток.")
  if (message.includes("patient time is already occupied")) return warning("Пациент уже занят", "Выберите время без пересечения с другими процедурами этого пациента.")
  if (message.includes("room") && message.includes("already occupied")) {
    const room = reason.match(/room "([^"]*)"/i)?.[1]
    return warning("Кабинет занят", room ? `Кабинет «${room}» уже используется. Выберите другое время.` : "Выберите свободное время для этой процедуры.")
  }
  if (message.includes("requires a separate earlier") || message.includes("prerequisite") || message.includes("relaxing procedure")) {
    return warning("Нельзя нарушить порядок процедур", "Для сложной процедуры нужна отдельная допустимая расслабляющая подготовка в тот же день. Сначала разместите подготовку или верните зависимый сеанс в остаток.")
  }
  if (message.includes("not editable")) return warning("Сеанс защищён от изменения", "В черновике можно переносить только его новые обязательные сеансы.")
  if (message.includes("invalid draft placement count") || message.includes("excess") || message.includes("unassigned") || message.includes("reclassified")) {
    return warning("Сеанс не входит в обязательный остаток", "Проверьте актуальные карточки оставшихся назначений.")
  }
  if (message.includes("invalid draft placement")) return warning("Недопустимое размещение", "Выберите обязательную назначенную процедуру и корректное время.")
  return warning("Изменение не соответствует ограничениям курса", "Проверьте назначения, даты и связанные процедуры. Черновик не изменён.")
}
