import type {ApiErrorContext} from "./error-message-context"
import type {UserErrorMessage} from "./error-message-types"

export const explainConflictError = (context: ApiErrorContext): UserErrorMessage => {
    const {reason, message, method, isCourseSession, isScheduleReport, isAppointment, isProcedure, isPlan, isAbsence} = context
    if (context.isSchedule && message.includes("schedule changed after preview")) {
        return {type: "warning", title: "Предпросмотр устарел", description: "Расписание не изменено. Выполните новый расчёт и подтвердите его результат."}
    }
    if (isCourseSession && message.includes("planDate does not match planId")) {
        return {type: "warning", title: "Выбран другой план лечения", description: "Обновите список курсов и выберите курс, которому принадлежит пациент. Сеанс не добавлен."}
    }
    if (isCourseSession && message.includes("patient course changed concurrently")) {
        return {type: "warning", title: "Курс изменился в другом окне", description: "Обновите список курсов, проверьте назначения и повторите добавление сеанса."}
    }
    if (isCourseSession && message.includes("this time is already occupied")) {
        return {type: "warning", title: "Выбранное время занято", description: "В это время уже есть запись пациента или занят выбранный кабинет. Выберите другой интервал."}
    }
    if (isCourseSession && (message.includes("procedure was removed from catalog") || message.includes("preparation procedure is unavailable"))) {
        return {type: "warning", title: "Процедура больше недоступна", description: "Обновите каталог и назначения курса. Сеанс не добавлен."}
    }
    if (isScheduleReport && message.includes("date does not match planid")) {
        return {type: "warning", title: "Дата не соответствует плану", description: "Выберите дату, указанную в выбранном плане лечения, и повторите загрузку отчёта."}
    }
    if (message.includes("optional session outside mandatory gap")) {
        return {type: "warning", title: "Дополнительная процедура вне свободного окна", description: "Дополнительный сеанс должен оставаться между обязательными процедурами пациента в один день. Перенесите или отмените дополнительный сеанс перед изменением обязательных записей."}
    }
    if (isAppointment && message.includes("course appointment duration must match catalog")) {
        const minutes = reason.match(/(\d+) minutes including preparation/i)?.[1]
        return {type: "warning", title: "Длительность не соответствует каталогу", description: minutes ? `Установите длительность сеанса ${minutes} мин с учётом подготовки. Запись не изменена.` : "Сохраните длительность процедуры с учётом подготовки по каталогу. Запись не изменена."}
    }
    if (isAppointment && message.includes("course appointment room must match catalog")) {
        return {type: "warning", title: "Кабинет не соответствует назначению", description: "Оставьте ранее забронированный кабинет или выберите кабинет этой процедуры из каталога. Запись не изменена."}
    }
    if (isAppointment && message.includes("course appointment start must match calendar time step")) {
        return {type: "warning", title: "Начало сеанса не соответствует шагу календаря", description: "Выберите допустимое время начала по настройкам календаря. Запись не изменена."}
    }
    if (message.includes("protected optional session does not fit new mandatory schedule")) {
        return {type: "warning", title: "Защищённая дополнительная процедура больше не помещается", description: "Новый обязательный график не оставляет подходящего окна для ранее изменённой вручную дополнительной записи. Отмените или перенесите её в календаре и повторите расчёт. Расписание не изменено."}
    }
    if (message.includes("protected session conflicts with current course assignments")) {
        return {type: "warning", title: "Конфликт с защищённым сеансом", description: "Ранее изменённый вручную сеанс больше не соответствует назначениям, времени или ограничениям курса. Проверьте защищённые записи в календаре. Расписание не изменено."}
    }
    if (message.includes("protected sessions prevent changing procedure classification")) {
        return {type: "warning", title: "Нельзя изменить тип защищённой процедуры", description: "У процедуры есть защищённые сеансы. Сначала согласуйте их изменение или отмену в календаре."}
    }
    if (isProcedure && message.includes("catalog revision changed")) {
        return {type: "warning", title: "Каталог изменился в другом окне", description: "Сохранение остановлено. Обновите страницу и проверьте процедуры перед повторной правкой."}
    }
    const weeklyConflict = reason.match(/procedure "([^"]+)" exceeds (\d+) sessions in seven days/i)
    if (weeklyConflict) {
        const [, procedure, limit] = weeklyConflict
        return {type: "warning", title: "Нарушен недельный лимит сеансов", description: `«${procedure}»: допускается максимум ${limit} сеанс. за любые 7 последовательных дней. Перенесите запись на более позднюю дату или уменьшите число сеансов. Изменяйте предел в каталоге только после согласования с врачом.`}
    }
    const intervalConflict = reason.match(/procedure "([^"]+)" requires (\d+) full days between starts/i)
    if (intervalConflict) {
        const [, procedure, rawGap] = intervalConflict
        const gap = Number(rawGap)
        return {type: "warning", title: gap === 0 ? "Не более одного сеанса в день" : "Не соблюдён перерыв между сеансами", description: gap === 0 ? `«${procedure}»: второй сеанс в тот же день запрещён, даже если в каталоге указан перерыв 0 дней. Выберите следующий разрешённый день.` : `«${procedure}»: между сеансами должно быть минимум ${gap} полных дней без этой процедуры. Перенесите повторный сеанс на более позднюю дату.`}
    }
    if (message.includes("requires a separate earlier") && message.includes("session on the same day")) {
        return {type: "warning", title: "Сначала нужна расслабляющая процедура", description: "Для этого пациента сложную процедуру можно провести только после отдельного расслабляющего сеанса в тот же день. Измените время связанной пары или перенесите обе процедуры."}
    }
    if ((isAppointment || context.isSchedule) && (message.includes("prerequisite") || message.includes("relaxing procedure"))) {
        return {type: "warning", title: "Нельзя нарушить порядок процедур", description: "Обязательная расслабляющая процедура должна предшествовать сложной в тот же день. Перенесите связанные сеансы вместе или выберите другое время."}
    }
    if (isAbsence && message.includes("manually edited")) {
        return {type: "warning", title: "Есть сеанс, изменённый вручную", description: "Он попадает в даты отсутствия. Сначала перенесите или отмените его в календаре, затем повторите перепланирование. Остальные записи не изменены."}
    }
    if (isAbsence && message.includes("schedule changed since absence preview")) {
        return {type: "warning", title: "Расписание изменилось", description: "Предварительный расчёт устарел. Повторно проверьте перенос перед сохранением отсутствия."}
    }
    if (isAbsence) {
        return {type: "warning", title: "Расписание изменилось", description: "Обновите страницу и заново проверьте даты отсутствия. Уже внесённые изменения сохранены."}
    }
    if (isProcedure && method === "DELETE") {
        return {type: "warning", title: "Процедуру пока нельзя удалить", description: "Она уже назначена пациенту. Сначала уберите её из назначений, затем попробуйте снова."}
    }
    if (isPlan || message.includes("changed concurrently")) {
        return {type: "warning", title: "Данные изменились в другом окне", description: "Чтобы не потерять чужие изменения, сохранение остановлено. Обновите страницу и проверьте данные."}
    }
    if (message.includes("minimum interval") || message.includes("cannot repeat")) {
        return {type: "warning", title: "Эту процедуру пока нельзя повторить", description: "Между сеансами должен пройти установленный интервал. Выберите более поздний день."}
    }
    if (message.includes("removed from catalog")) {
        return {type: "warning", title: "Процедура больше не доступна", description: "Её удалили из каталога. Обновите страницу и выберите другую процедуру."}
    }
    if (message.includes("occupied") || message.includes("conflict")) {
        return {type: "warning", title: "Выбранное время занято", description: "Выберите другое время или день и повторите попытку."}
    }
    return {type: "warning", title: "Не удалось выполнить изменение", description: "Данные могли измениться. Обновите страницу и попробуйте ещё раз."}
}
