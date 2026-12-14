import type {ApiErrorContext} from "./error-message-context"
import type {UserErrorMessage} from "./error-message-types"

export const explainUnprocessableEntityError = (context: ApiErrorContext): UserErrorMessage => {
    const {reason, message, isPlan, isSchedule, isCourseSession, isAbsence, unscheduledCount, searchStatus, infeasibilityProof} = context
    if (isPlan && message.includes("protected calendar appointments")) {
        return {type: "warning", title: "Нельзя удалить пациента с активными записями", description: "Сначала перенесите или отмените его защищённые записи в календаре. После этого можно будет удалить пациента из плана."}
    }
    if (isPlan && message.includes("additional sessions for procedures removed from the course")) {
        return {type: "warning", title: "Процедура используется дополнительным сеансом", description: "Оставьте процедуру в курсе или сначала отмените связанные с ней дополнительные сеансы. План и календарь не изменены."}
    }
    if (isCourseSession && message.includes("outside the patient's treatment period")) {
        return {type: "warning", title: "Дата вне периода лечения", description: "Выберите день между датами поступления и выписки пациента. Сеанс не добавлен."}
    }
    if (isCourseSession && message.includes("patient is absent on this date")) {
        return {type: "warning", title: "Пациент отсутствует в этот день", description: "Выберите другую дату или сначала измените период отсутствия."}
    }
    if (isCourseSession && message.includes("optional session outside mandatory gap")) {
        return {type: "warning", title: "Дополнительная процедура вне свободного промежутка", description: "Выберите время между двумя основными сеансами этого пациента в тот же день. Сеанс не добавлен."}
    }
    if (isCourseSession && message.includes("duration must be") && message.includes("including preparation")) {
        const minutes = reason.match(/must be (\d+) minutes including preparation/i)?.[1]
        return {type: "warning", title: "Длительность не соответствует каталогу", description: minutes ? `Для этой процедуры требуется ${minutes} мин с учётом подготовки. Время окончания рассчитывается автоматически.` : "Используйте длительность процедуры из каталога с учётом подготовки."}
    }
    if (isCourseSession && message.includes("assigned room")) {
        return {type: "warning", title: "Процедуре назначен другой кабинет", description: "Выберите кабинет, указанный для процедуры в каталоге."}
    }
    if (isCourseSession && message.includes("outside organization hours")) {
        return {type: "warning", title: "Время вне графика организации", description: "Выберите рабочий интервал без перерывов. Сеанс не добавлен."}
    }
    if (isCourseSession && message.includes("not enough prerequisite sessions")) {
        return {type: "warning", title: "Недостаточно подготовительных сеансов", description: "Назначьте необходимое количество расслабляющих процедур или измените обязательную связь в курсе."}
    }
    if (isCourseSession && message.includes("too many sessions")) {
        return {type: "warning", title: "Превышен лимит сеансов курса", description: "Уменьшите количество назначений в курсе перед добавлением ещё одного сеанса."}
    }
    if (isCourseSession && message.includes("course appointment start must match calendar time step")) {
        return {type: "warning", title: "Начало сеанса не соответствует шагу календаря", description: "Выберите начало, кратное шагу календаря относительно начала рабочего дня."}
    }
    if (isCourseSession && (message.includes("prerequisite") || message.includes("relaxing procedure"))) {
        return {type: "warning", title: "Нельзя нарушить порядок процедур", description: "Проверьте обязательную подготовку: расслабляющий сеанс должен предшествовать связанной сложной процедуре в тот же день."}
    }
    if (isCourseSession) {
        const weeklyConflict = reason.match(/procedure "([^"]+)" exceeds (\d+) sessions in seven days/i)
        if (weeklyConflict) {
            const [, procedure, limit] = weeklyConflict
            return {type: "warning", title: "Нарушен недельный лимит сеансов", description: `«${procedure}»: допускается максимум ${limit} сеанс. за любые 7 последовательных дней. Выберите другую дату.`}
        }
        const intervalConflict = reason.match(/procedure "([^"]+)" requires (\d+) full days between starts/i)
        if (intervalConflict) {
            const [, procedure, rawGap] = intervalConflict
            const gap = Number(rawGap)
            return {type: "warning", title: gap === 0 ? "Не более одного сеанса в день" : "Не соблюдён перерыв между сеансами", description: gap === 0 ? `«${procedure}»: второй сеанс в тот же день запрещён.` : `«${procedure}»: между сеансами должно пройти минимум ${gap} полных дней.`}
        }
    }
    if (isPlan && message.includes("prerequisite alternatives must")) {
        return {type: "warning", title: "Проверьте альтернативную подготовку", description: "Основная процедура должна быть обязательной и нерасслабляющей, а все варианты подготовки — обязательными расслабляющими процедурами."}
    }
    if (isSchedule && (message.includes("manually protected") || message.includes("защищённые сеансы парой"))) {
        return {type: "warning", title: "Связанные сеансы изменены вручную", description: "Для сложной процедуры необходим более ранний расслабляющий сеанс в тот же день. Проверьте и при необходимости перенесите обе записи вместе, затем повторите расчёт."}
    }
    if (isPlan && message.includes("prerequisite must be a relaxing")) {
        return {type: "warning", title: "Неверно выбрана расслабляющая процедура", description: "Укажите в связке процедуру, отмеченную в каталоге как расслабляющая, либо отмените обязательную связку."}
    }
    if (isPlan && message.includes("not enough prerequisite sessions")) {
        return {type: "warning", title: "Недостаточно расслабляющих сеансов", description: "Для каждого сложного сеанса нужен один назначенный расслабляющий. Увеличьте количество расслабляющих сеансов или уменьшите количество сложных."}
    }
    if (isPlan && message.includes("linked procedure sessions must remain mandatory")) {
        return {type: "warning", title: "Связанные процедуры обязательны", description: "Снимите признак дополнительной процедуры или сначала согласуйте изменение обязательной связи."}
    }
    if (isPlan && message.includes("invalid optional session count")) {
        return {type: "warning", title: "Неверное количество дополнительных сеансов", description: "Дополнительных сеансов должно быть от нуля до общего количества назначенных сеансов."}
    }
    if (isSchedule && message.includes("no mandatory procedures assigned to patients")) {
        return {type: "warning", title: "Нет обязательных назначений", description: "Оставьте хотя бы один обязательный сеанс. Дополнительные сеансы размещаются только между обязательными."}
    }
    if (isSchedule && message.includes("no procedures assigned to patients")) {
        return {type: "warning", title: "Нет назначенных процедур", description: "Добавьте пациенту процедуры и число сеансов, сохраните назначения и повторите составление расписания."}
    }
    if (isAbsence && message.includes("cannot be rescheduled")) {
        return {type: "warning", title: "Не удалось перенести все сеансы", description: "В оставшийся срок лечения не хватает свободного времени. Измените период отсутствия или срок лечения. Расписание не изменено."}
    }
    if (isAbsence) {
        return {type: "warning", title: "Даты отсутствия не подходят", description: "Выберите дни в пределах срока пребывания пациента. Уже прошедшие периоды нельзя отмечать задним числом."}
    }
    if (message.includes("outside organization hours") || message.includes("overlaps a closure")) {
        return {type: "warning", title: "Организация в это время не принимает", description: "Выберите рабочий день и время без перерыва. График работы можно изменить в настройках календаря."}
    }
    if (message.includes("outside patient treatment period")) {
        return {type: "warning", title: "Дата вне срока пребывания", description: "Выберите день, когда пациент ещё находится на лечении."}
    }
    if (isSchedule) {
        if (unscheduledCount === 0 && !searchStatus) return {type: "error", title: "Не удалось проверить расписание", description: "Сервер отклонил расчёт, но не указал конкретное ограничение или пациента. Расписание не изменено. Повторите расчёт; если ошибка останется, сообщите ответственному за программу. Не меняйте назначения наугад."}
        const details = unscheduledCount > 0 ? `Не размещено обязательных сеансов: ${unscheduledCount}. Расписание не изменено.` : "Проверьте назначения, даты лечения и ограничения курса."
        if (searchStatus === "infeasible") return {type: "warning", title: "Полный график невозможен", description: [infeasibilityProof, details].filter(Boolean).join("\n")}
        if (searchStatus === "search_exhausted") return {type: "warning", title: "Не найден полный график", description: ["Поиск завершился без полного решения. Невозможность не доказана.", details].join("\n")}
        return {type: "warning", title: "Не удалось составить полный график", description: details}
    }
    return {type: "warning", title: "Эти данные пока нельзя сохранить", description: "Проверьте выбранные даты и количество процедур."}
}
