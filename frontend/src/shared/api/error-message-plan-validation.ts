import type {ApiErrorContext} from "./error-message-context"
import type {UserErrorMessage} from "./error-message-types"

export const explainPlanValidationError = (context: ApiErrorContext): UserErrorMessage | null => {
    const {reason, message, isPlan, isSchedule} = context
    if (!(isPlan || isSchedule) || (context.status !== 400 && context.status !== 422)) return null
    const patient = reason.match(/\bpatient (\d+)\b/i)?.[1]
    const subject = patient ? `Пациент № ${patient}: ` : ""
    if (isPlan && message === "invalid day plan") {
        return {type: "error", title: "Не удалось сохранить рабочий план", description: "Сервер отклонил данные рабочего плана, не указав ошибку в назначениях пациента. Обновите страницу и повторите сохранение. Если ошибка повторится, сообщите ответственному за программу. Не изменяйте назначения наугад."}
    }
    if (message.includes("invalid treatment period") || message.includes("invalid treatment date") || message.includes("valid arrival/departure range") || message.includes("needs both arrivaldate and departuredate") || message.includes("treatment range must be between 1 and 365 days") || message.includes("staydays does not match")) {
        return {type: "warning", title: "Некорректный период лечения", description: `${subject}проверьте даты поступления и выезда. Выберите период от 1 до 365 дней, дата выезда не должна быть раньше даты поступления. Изменения не применены.`}
    }
    const prerequisite = reason.match(/patient (\d+) needs at least (\d+) sessions of relaxing procedure "([^"\r\n]+)"/i)
    if (prerequisite) {
        const [, number, count, procedure] = prerequisite
        return {type: "warning", title: "Недостаточно расслабляющих сеансов", description: `Пациент № ${number}: для «${procedure}» требуется не менее ${count} сеансов. Проверьте количество подготовительных и связанных сеансов. Расписание не изменено.`}
    }
    if (message.includes("not enough prerequisite sessions assigned") || message.includes("invalid relaxing prerequisite")) {
        return {type: "warning", title: "Проверьте обязательную подготовку", description: `${subject}проверьте, что каждая связанная сложная процедура обеспечена отдельным обязательным расслабляющим сеансом. Уточните число сеансов и выбранную связь. Изменения не применены.`}
    }
    if (isSchedule && message.includes("too many sessions in one treatment plan")) {
        return {type: "warning", title: "Превышен лимит расчёта расписания", description: "В рабочем плане больше 3000 обязательных сеансов. Согласуйте уменьшение объёма расчёта. Расписание не изменено."}
    }
    if (isPlan && message.includes("selected patient is not in the plan")) {
        return {type: "warning", title: "Выбранного пациента нет в рабочем плане", description: "Обновите страницу и выберите пациента из актуального списка. Изменения не сохранены."}
    }
    return null
}
