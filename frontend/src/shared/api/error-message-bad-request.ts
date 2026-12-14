import type {ApiErrorContext} from "./error-message-context"
import type {UserErrorMessage} from "./error-message-types"

export const explainBadRequestError = (context: ApiErrorContext): UserErrorMessage => {
    const {message, isPlan, isSchedule, isProcedure, isAbsence, isSettings, isCourseSession} = context
    if ((isPlan || isSchedule || isProcedure) && message.includes("invalid request body")) {
        return {type: "warning", title: "Сервер не принял формат данных", description: "Изменения не сохранены. Возможна несовместимость версий приложения и сервера. Не меняйте назначения из-за этой ошибки; проверьте обновление сервера и повторите сохранение."}
    }
    if (isCourseSession && message.includes("invalid request body")) {
        return {type: "error", title: "Сервер не поддерживает формат сеанса", description: "Похоже, интерфейс и серверная часть запущены на разных версиях. Обновите серверную часть и повторите добавление. Сеанс не создан."}
    }
    if (isProcedure && message.includes("linked procedures must preserve their relaxing")) {
        return {type: "warning", title: "Процедура участвует в обязательной подготовке", description: "Сначала измените связанные назначения пациентов, затем измените тип процедуры."}
    }
    if (isPlan && message.includes("invalid procedure prerequisite alternatives")) {
        return {type: "warning", title: "Проверьте альтернативную подготовку", description: "Выберите допустимые расслабляющие процедуры и убедитесь, что они назначены этому пациенту."}
    }
    if (isSchedule && message.includes("experimental cp-sat does not support alternative relaxing procedures")) {
        return {type: "warning", title: "Тестовый CP-SAT пока не поддерживает альтернативы", description: "Используйте основной Go-планировщик."}
    }
    if (isProcedure && message.includes("linked procedure sessions must remain mandatory")) {
        return {type: "warning", title: "Связанные процедуры обязательны", description: "Сначала согласуйте изменение обязательной связи, затем отметьте процедуру дополнительной."}
    }
    if (isSchedule && message.includes("experimental solver supports at most 80 sessions")) {
        return {type: "warning", title: "Слишком большой курс для тестового оптимизатора", description: "Текущий локальный CP-SAT поддерживает до 80 сеансов за один расчёт. Уменьшите число назначений для проверки."}
    }
    if (isSchedule && message.includes("experimental solver supports at most 31 days")) {
        return {type: "warning", title: "Слишком длительный курс для тестового оптимизатора", description: "Текущая локальная версия CP-SAT рассчитывает курс продолжительностью до 31 дня."}
    }
    if (isAbsence) return {type: "warning", title: "Проверьте даты отсутствия", description: "Укажите даты начала и окончания и причину отсутствия."}
    if (isProcedure) return {type: "warning", title: "Проверьте данные процедуры", description: "Укажите название, длительность, интервал и количество сеансов в допустимых пределах."}
    if (isPlan && message.includes("treatment dates must fall")) return {type: "warning", title: "Даты вне периода плана", description: "Даты поступления и выезда должны быть в течение 365 дней после выбранной даты плана. Измените даты пациента или дату плана."}
    if (isPlan && message.includes("staydays does not match")) return {type: "warning", title: "Даты лечения не совпадают с длительностью", description: "Выберите срок пребывания от 1 до 365 дней и повторите сохранение."}
    if (isPlan && message.includes("invalid procedure prerequisite")) return {type: "warning", title: "Неверная зависимость процедур", description: "Назначьте пациенту обе процедуры: сложную и расслабляющую. Связка доступна для высокой тяжести."}
    if (isPlan || isSchedule) return {type: "error", title: isPlan ? "Не удалось сохранить назначения" : "Не удалось проверить расписание", description: "Сервер отклонил запрос, но не указал конкретную ошибку в назначениях. Изменения не применены. Повторите действие; если ошибка останется, сообщите ответственному за программу."}
    if (isSettings) return {type: "warning", title: "Проверьте настройки календаря", description: "Выберите допустимое время начала и окончания рабочего дня."}
    return {type: "warning", title: "Проверьте введённые данные", description: "Исправьте заполненные поля и попробуйте ещё раз."}
}
