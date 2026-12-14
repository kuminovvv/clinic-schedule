import {Button} from "@/shared/ui/shadcn/button"
import {DatePicker} from "@/shared/ui/shadcn/date-picker"
import {Input} from "@/shared/ui/shadcn/input"
import {Label} from "@/shared/ui/shadcn/label"
import {Select, SelectContent, SelectItem, SelectTrigger, SelectValue} from "@/shared/ui/shadcn/select"
import {Textarea} from "@/shared/ui/shadcn/textarea"
import {Cancel01StrokeRoundedIcon as X} from "@/shared/lib/icons"
import {colorOptions, courseOptionKey, courseOptionLabel} from "./appointment-dialog-helpers"
import type {AppointmentDialogProps} from "./appointment-dialog-types"
import type {useAppointmentDialogForm} from "./use-appointment-dialog-form"

type AppointmentDialogFormContentProps = Pick<AppointmentDialogProps,
    "appointment" | "copyFrom" | "procedures" | "patientCourses" | "patientCoursesLoading" |
    "patientCoursesError" | "onRetryPatientCourses" | "timeStepMinutes" | "onDelete" | "onDuplicate" | "onFindMove"
> & {form: ReturnType<typeof useAppointmentDialogForm>}

export const AppointmentDialogFormContent = (props: AppointmentDialogFormContentProps) => {
    const {
        appointment, copyFrom, procedures, patientCourses, patientCoursesLoading = false,
        patientCoursesError = false, onRetryPatientCourses, timeStepMinutes, onDelete, onDuplicate, onFindMove,
        form,
    } = props
    const {
        title, setTitle, date, startTime, endDate, setEndDate, endTime, setEndTime,
        description, setDescription, room, setRoom, patientNumber, setPatientNumber, color, setColor,
        error, entryMode, selectedCourseKey, selectedProcedureId, savingCourseSession,
        selectedCourse, selectedProcedure, availablePatientNumbers, isAdditionalSession,
        handleClose, handleSubmit, handleEntryModeChange, handleCourseChange,
        handleProcedureChange, handleDateChange, handleStartTimeChange,
    } = form
    const selectableProcedures = isAdditionalSession && selectedCourse?.procedureIds
        ? procedures.filter(procedure => selectedCourse.procedureIds?.includes(procedure.id))
        : procedures

    return <section className="w-full min-w-0">
        <div className="mb-6 flex items-start justify-between gap-4">
            <div>
                <p className="text-sm font-medium text-blue-600">Запись в расписании</p>
                <h2 className="mt-1 text-xl font-semibold tracking-tight text-slate-900" id="appointment-dialog-title">
                    {appointment?.status === "cancelled" ? "Восстановить запись" : copyFrom ? "Копия записи" : appointment ? "Редактировать запись" : "Новая запись"}
                </h2>
            </div>
            <Button aria-label="Закрыть окно" className="rounded-lg text-slate-500 hover:text-slate-900" onClick={handleClose} size="icon" type="button" variant="ghost">
                <X className="size-4" />
            </Button>
        </div>

        <form className="w-full min-w-0 space-y-4" onSubmit={handleSubmit}>
            {!appointment && !copyFrom && <div className="grid grid-cols-2 gap-2 rounded-xl bg-slate-100 p-1">
                <Button className="h-auto min-w-0 whitespace-normal rounded-lg px-2 py-2 text-center text-xs leading-tight" onClick={() => handleEntryModeChange("event")} type="button" variant={entryMode === "event" ? "default" : "ghost"}>Обычное окно</Button>
                <Button className="h-auto min-w-0 whitespace-normal rounded-lg px-2 py-2 text-center text-xs leading-tight" disabled={patientCoursesLoading || (!patientCourses.length && !patientCoursesError) || !procedures.length} onClick={() => handleEntryModeChange("course-session")} type="button" variant={entryMode === "course-session" ? "default" : "ghost"}>Добавить один сеанс</Button>
            </div>}

            {entryMode === "course-session" ? <>
                {patientCoursesError && <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800" role="alert">
                    <span>Не удалось загрузить список курсов. Сеанс пока нельзя добавить.</span>
                    <Button type="button" size="sm" variant="outline" onClick={onRetryPatientCourses}>Повторить загрузку</Button>
                </div>}
                {patientCoursesLoading && <p className="text-sm text-slate-500" role="status">Загружаем курсы пациентов…</p>}
                <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                    Курс пациента
                    <Select disabled={patientCoursesLoading || patientCoursesError} onValueChange={handleCourseChange} value={selectedCourseKey}>
                        <SelectTrigger aria-label="Курс пациента" className="h-11 w-full min-w-0 max-w-full overflow-hidden rounded-xl bg-white px-3 text-base [&_[data-slot=select-value]]:min-w-0 [&_[data-slot=select-value]]:max-w-full [&_[data-slot=select-value]]:overflow-hidden [&_[data-slot=select-value]]:text-ellipsis [&_[data-slot=select-value]]:whitespace-nowrap">
                            <SelectValue className="min-w-0 max-w-full flex-1 truncate">{selectedCourse ? courseOptionLabel(selectedCourse) : "Выберите пациента и курс"}</SelectValue>
                        </SelectTrigger>
                        <SelectContent>{patientCourses.map(course => <SelectItem key={courseOptionKey(course)} value={courseOptionKey(course)}>{courseOptionLabel(course)}</SelectItem>)}</SelectContent>
                    </Select>
                </Label>
                <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                    Процедура
                    <Select onValueChange={handleProcedureChange} value={selectedProcedureId}>
                        <SelectTrigger aria-label="Процедура для курса" className="h-11 w-full min-w-0 rounded-xl bg-white px-3 text-base">
                            <SelectValue className="min-w-0 truncate">{selectedProcedure?.name ?? "Выберите процедуру"}</SelectValue>
                        </SelectTrigger>
                        <SelectContent>{selectableProcedures.map(procedure => <SelectItem key={procedure.id} value={procedure.id}>{procedure.name}{procedure.isOptional ? " · дополнительная" : ""}</SelectItem>)}</SelectContent>
                    </Select>
                </Label>
                <p className="-mt-2 text-xs leading-relaxed text-slate-500">
                    {isAdditionalSession ? "Сеанс будет добавлен отдельно к выбранному курсу, без изменения дат лечения и планового количества процедур." : "Сеанс будет добавлен в выбранный лечебный курс: количество назначенных сеансов увеличится на один. Запись сразу появится в расписании. Название сформируется автоматически, но его можно изменить."}
                    {selectedProcedure?.isOptional ? " Процедура с пометкой «дополнительная» должна находиться между двумя основными сеансами в этот день." : ""}
                    {selectedCourse?.severity === "high" && selectedProcedure?.defaultPrerequisiteId && procedures.find(item => item.id === selectedProcedure.defaultPrerequisiteId)?.name
                        ? ` Перед процедурой необходим отдельный сеанс подготовки: ${procedures.find(item => item.id === selectedProcedure.defaultPrerequisiteId)?.name}.`
                        : ""}
                </p>
            </> : <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                Кому назначить
                <Select disabled={Boolean(appointment?.sourceCourseId || appointment?.sourcePlanId || appointment?.sourcePlanDate)} onValueChange={value => setPatientNumber(value === "unassigned" ? undefined : Number(value))} value={patientNumber == null ? "unassigned" : String(patientNumber)}>
                    <SelectTrigger aria-label="Пациент записи" className="h-11 w-full rounded-xl bg-white px-3 text-base">
                        <SelectValue>{patientNumber == null ? "Общая запись — без пациента" : `Пациент ${patientNumber}`}</SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                        <SelectItem value="unassigned">Общая запись — без пациента</SelectItem>
                        {availablePatientNumbers.map(number => <SelectItem key={number} value={String(number)}>Пациент {number}</SelectItem>)}
                    </SelectContent>
                </Select>
                <span className="block text-xs font-normal leading-relaxed text-slate-500">
                    {appointment?.sourceCourseId || appointment?.sourcePlanId || appointment?.sourcePlanDate
                        ? "Запись относится к лечебному курсу. Пациента можно изменить только через назначения курса."
                        : availablePatientNumbers.length === 0
                            ? "Сохранённых пациентов пока нет. Сначала добавьте пациента в план лечения."
                            : patientNumber == null
                                ? "Общая запись не привязана к пациенту и учитывается как занятость всего расписания."
                                : "Обычное окно будет связано с пациентом, но не изменит его лечебный курс."}
                </span>
            </Label>}

            <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                Название
                <Input autoFocus className="h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-base font-normal outline-none transition focus:border-blue-400 focus:ring-4 focus:ring-blue-100" onChange={event => setTitle(event.target.value)} maxLength={120} placeholder={entryMode === "course-session" ? "Название процедуры" : "Например, планёрка"} required value={title}/>
            </Label>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                <Label className="block space-y-1.5 text-sm font-medium text-slate-700 sm:col-span-3">
                    Дата
                    <DatePicker ariaLabel="Дата записи" className="h-11 rounded-xl px-3 text-base" dateKey={date} onChange={handleDateChange}/>
                </Label>
                <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                    Начало
                    <Input className="h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-base font-normal outline-none transition focus:border-blue-400 focus:ring-4 focus:ring-blue-100" onChange={event => handleStartTimeChange(event.target.value)} required step={timeStepMinutes * 60} type="time" value={startTime}/>
                </Label>
                <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                    Окончание
                    <Input className="h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-base font-normal outline-none transition focus:border-blue-400 focus:ring-4 focus:ring-blue-100" onChange={event => setEndTime(event.target.value)} disabled={entryMode === "course-session"} required step={timeStepMinutes * 60} type="time" value={endTime}/>
                </Label>
                <Label className="block space-y-1.5 text-sm font-medium text-slate-700 sm:col-span-3">
                    Дата окончания
                    <DatePicker ariaLabel="Дата окончания записи" className="h-11 rounded-xl px-3 text-base" dateKey={endDate} disabled={entryMode === "course-session"} minDateKey={date} onChange={setEndDate}/>
                </Label>
                <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                    Цвет
                    <Select onValueChange={value => setColor(value as (typeof colorOptions)[number]["value"])} value={color}>
                        <SelectTrigger aria-label="Цвет записи" className="h-11 w-full rounded-xl bg-white px-3 text-base"><SelectValue>{colorOptions.find(option => option.value === color)?.label}</SelectValue></SelectTrigger>
                        <SelectContent>{colorOptions.map(option => <SelectItem key={option.value} value={option.value}>{option.label}</SelectItem>)}</SelectContent>
                    </Select>
                </Label>
            </div>

            {entryMode === "course-session" && selectedProcedure && <p className="-mt-2 text-xs text-slate-500">Длительность по каталогу: {selectedProcedure.durationMinutes + selectedProcedure.preparationMinutes} мин{selectedProcedure.preparationMinutes ? `, из них ${selectedProcedure.preparationMinutes} мин подготовка` : ""}. Время окончания рассчитывается автоматически.</p>}
            <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                Кабинет (необязательно)
                <Input aria-label="Кабинет записи" className="h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-base font-normal" disabled={entryMode === "course-session" && Boolean(selectedProcedure?.room)} maxLength={80} onChange={event => setRoom(event.target.value)} placeholder="Не указан — общий график" value={room}/>
            </Label>
            <Label className="block space-y-1.5 text-sm font-medium text-slate-700">
                Заметки
                <Textarea className="min-h-24 w-full resize-y rounded-xl border border-slate-200 bg-white p-3 text-base font-normal outline-none transition focus:border-blue-400 focus:ring-4 focus:ring-blue-100" onChange={event => setDescription(event.target.value)} maxLength={1000} placeholder="Заметки без персональных данных" value={description}/>
            </Label>
            {error && <p className="text-sm text-red-600">{error}</p>}

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-100 pt-4">
                {appointment ? <div className="flex flex-wrap items-center gap-1">
                    {appointment.status !== "cancelled" && <Button className="h-9 rounded-lg px-2.5 text-xs font-semibold text-blue-700 hover:bg-blue-50" onClick={() => onFindMove(appointment)} type="button" variant="ghost">Подобрать время переноса</Button>}
                    {appointment.status !== "cancelled" && !appointment.sourceCourseId && !appointment.sourcePlanId && !appointment.sourcePlanDate && !appointment.procedureId && !appointment.generatedByPlanner && <Button className="h-9 rounded-lg px-2.5 text-xs font-semibold text-blue-700 hover:bg-blue-50" onClick={() => onDuplicate(appointment)} type="button" variant="ghost">Копировать</Button>}
                    <Button className="rounded-xl px-3 py-2 text-sm font-medium text-red-600 transition hover:bg-red-50 disabled:cursor-not-allowed disabled:opacity-50" disabled={appointment.status === "cancelled"} onClick={() => {handleClose();onDelete(appointment.id)}} type="button" variant="ghost">{appointment.status === "cancelled" ? "Запись отменена" : "Отменить запись"}</Button>
                </div> : <span/>}
                <div className="flex min-w-0 flex-wrap justify-end gap-2">
                    <Button className="rounded-xl px-4 py-2.5 text-sm font-medium text-slate-600 transition hover:bg-slate-100" onClick={handleClose} type="button" variant="ghost">Отмена</Button>
                    <Button className="rounded-xl bg-blue-600 px-4 py-2.5 text-sm font-medium text-white shadow-sm transition hover:bg-blue-700" disabled={savingCourseSession} type="submit">{savingCourseSession ? "Добавляем…" : entryMode === "course-session" ? "Добавить сеанс в курс" : copyFrom ? "Создать копию" : "Сохранить"}</Button>
                </div>
            </div>
        </form>
    </section>
}
