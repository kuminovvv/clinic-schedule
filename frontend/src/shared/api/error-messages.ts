import {createApiErrorContext} from "./error-message-context"
import {explainBadRequestError} from "./error-message-bad-request"
import {explainConflictError} from "./error-message-conflicts"
import {explainPlanValidationError} from "./error-message-plan-validation"
import {explainUnprocessableEntityError} from "./error-message-unprocessable"
import type {ApiFailure, UserErrorMessage} from "./error-message-types"

export type {ApiFailure, UserErrorMessage} from "./error-message-types"

// Never show raw server errors, status codes, or internal component names to users.
export const explainApiError = (failure: ApiFailure): UserErrorMessage => {
    const context = createApiErrorContext(failure)
    const {status, message, isPlan, isSchedule, isAppointment} = context

    if (message === "invalid response body") {
        return {type: "error", title: "Не удалось прочитать полученные данные", description: "Попробуйте повторить действие. Если проблема останется, обратитесь к ответственному сотруднику."}
    }
    if (status === undefined) {
        return {type: "error", title: "Не удалось связаться с программой", description: "Проверьте подключение и повторите действие."}
    }

    // Prefer specific plan/course validation over generic status handling.
    if ((isPlan || isSchedule) && (status === 400 || status === 422)) {
        const validationNotice = explainPlanValidationError(context)
        if (validationNotice) return validationNotice
    }
    if (status === 409) return explainConflictError(context)
    if (status === 422) return explainUnprocessableEntityError(context)
    if (status === 400) return explainBadRequestError(context)
    if (status === 401 || status === 403) {
        return {type: "warning", title: "Недостаточно прав", description: "Вы не можете выполнить это действие. Обратитесь к ответственному сотруднику."}
    }
    if (status === 404) {
        return {type: "warning", title: "Запись не найдена", description: "Возможно, её уже удалили. Обновите страницу и проверьте список."}
    }
    if (status === 429) {
        return {type: "warning", title: "Слишком много действий подряд", description: "Подождите немного и попробуйте снова."}
    }
    if (isSchedule && status === 503 && message.includes("hybrid schedule optimizer is busy")) {
        return {type: "warning", title: "Расчёт уже выполняется", description: "Дождитесь завершения текущего расчёта и повторите предпросмотр. Расписание не изменено."}
    }
    if (isSchedule && status === 503 && message.includes("hybrid schedule optimizer is unavailable")) {
        return {type: "error", title: "Оптимизатор временно недоступен", description: "Расписание не изменено. Повторите расчёт или обратитесь к ответственному сотруднику."}
    }
    if (status >= 500) {
        return {type: "error", title: "Программа временно недоступна", description: "Изменение не удалось сохранить. Подождите немного и повторите попытку."}
    }
    return {
        type: "error",
        title: isAppointment ? "Не удалось сохранить запись" : "Не удалось выполнить действие",
        description: "Попробуйте ещё раз. Если проблема повторится, обратитесь к ответственному сотруднику.",
    }
}
