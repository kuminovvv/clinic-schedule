import {useRouter} from "next/navigation"
import {formatDateTimeLocal, addDays} from "@/shared/lib/calendar-date"
import {notify} from "@/shared/lib/notifications"
import {usePageDrivenScroll} from "@/shared/lib/hooks/use-page-driven-scroll"
import {CalendarToolbar} from "./calendar-toolbar"
import {ClearScheduleDialog} from "./clear-schedule-dialog"
import {WeekGrid} from "./week-grid"
import {WeekPatientGrid} from "./week-patient-grid"
import {WeekRoomGrid} from "./week-room-grid"
import {AvailabilityDialog} from "./availability-dialog"
import {AdditionalSessionConfirmationDialog} from "./additional-session-confirmation-dialog"
import {CalendarPrintReport} from "./calendar-print-report"
import {roomKey} from "./availability"
import {parseDateKey, patientFilterTabId} from "./calendar-helpers"
import {AppointmentDialog} from "@/features/manage-appointment/ui/appointment-dialog"
import {AppointmentMoveDialog} from "@/features/manage-appointment/ui/appointment-move-dialog"
import type {CalendarContentProps} from "./calendar-content-types"

export const CalendarContent = (props: CalendarContentProps) => {
    const {state, actions} = props
    const {
        selectedDate, selectedDay, viewMode, selectedRoom, appointments, patientFilterOptions,
        selectedPatientOption, selectedPatientContext,
        assignablePatientNumbers, procedures, proceduresLoading, proceduresError, relaxingProcedureIds, rooms, calendarSettings, currentTime,
        isWeekLoading, storageError, patientCourses, patientCoursesLoading, patientCoursesError,
        dialog, pendingMove, clearDialogOpen, availabilitySearch, slotPreview, pendingAdditionalSession, possibleIntervals,
        previewStillAvailable, isExportingPdf, isClearingSchedule, isMovingAppointment,
    } = state
    const {
        setSelectedDate, setSelectedDay, setViewMode, setSelectedRoom, setSelectedPatientKey,
        setSelectedPatientOptionSnapshot, setDialog, setPendingMove, setClearDialogOpen,
        setAvailabilitySearch, setSlotPreview, setPatientCoursesReloadVersion, setStorageError,
        setReloadVersion, openSearch, showSlot, chooseSlot, handleCreate, handleExportPdf,
        handleClearSchedule, handleSave, handleAddCourseSession, handleDelete, handleMoveAppointment,
        confirmMoveAppointment, confirmAdditionalSession, cancelAdditionalSession, handleDuplicate,
    } = actions
    const router = useRouter()
    const {trackRef, panelRef, viewportRef, contentRef, panelStyle} = usePageDrivenScroll({
        topOffset: 8,
        bottomGap: 8,
        enabled: viewMode !== "agenda" && (viewMode !== "rooms" || selectedRoom !== null),
    })
    const roomAppointments = selectedRoom === null ? appointments : appointments.filter(item => item.patientNumber == null || roomKey(item.room) === roomKey(selectedRoom))
    const isRoomOverview = viewMode === "rooms" && selectedRoom === null

    return <>
        <CalendarPrintReport snapshot={state.printSnapshot ?? null}/>
        <div className="mx-0 mb-0 w-full max-w-none px-2 pt-2 sm:px-3" ref={trackRef}>
            <main data-testid="calendar-surface" className="sticky flex min-h-0 w-full flex-col overflow-clip rounded-[14px] border border-site-border bg-site-surface text-site-text shadow-[0_1px_2px_rgb(15_23_42_/_3%),0_8px_24px_rgb(15_23_42_/_3%)]" ref={panelRef} style={panelStyle}>
                <CalendarToolbar
                    date={selectedDate}
                    viewMode={viewMode}
                    onChangeViewMode={mode => {setViewMode(mode);setSelectedRoom(null);setSlotPreview(null)}}
                    onSelectDate={dateKey => {
                        const nextDate = parseDateKey(dateKey)
                        if (!nextDate) return
                        setSlotPreview(null)
                        setSelectedDate(nextDate)
                        setSelectedDay(nextDate)
                    }}
                    onSelectPatient={key => {
                        setSelectedPatientKey(key)
                        setSelectedPatientOptionSnapshot(key ? patientFilterOptions.find(option => option.key === key) ?? null : null)
                    }}
                    patientOptions={patientFilterOptions}
                    selectedPatientKey={selectedPatientOption?.key ?? null}
                    onCreate={handleCreate}
                    onExportPdf={() => void handleExportPdf()}
                    isExportDisabled={isWeekLoading || storageError === "read" || isExportingPdf}
                    isExportingPdf={isExportingPdf}
                    onFindAvailability={() => openSearch({room: viewMode === "rooms" ? selectedRoom ?? undefined : undefined, ...selectedPatientContext})}
                    onClearSchedule={() => setClearDialogOpen(true)}
                    isClearingSchedule={isClearingSchedule}
                    onMoveWeek={offset => {
                        setSlotPreview(null)
                        const daysToMove = viewMode === "day" ? offset : offset * 7
                        setSelectedDate(date => addDays(date, daysToMove))
                        setSelectedDay(day => addDays(day, daysToMove))
                    }}
                    onToday={() => {
                        setSlotPreview(null)
                        const today = new Date()
                        setSelectedDate(today)
                        setSelectedDay(today)
                    }}
                />
                {viewMode === "rooms" && selectedRoom !== null && <div className="flex shrink-0 flex-wrap items-center gap-3 border-b border-slate-200 px-5 py-3 text-sm">
                    <button type="button" className="font-medium text-blue-700 hover:underline" onClick={() => {setSelectedRoom(null);setSlotPreview(null)}}>← Все кабинеты</button>
                    <label className="flex min-w-0 items-center gap-2">Кабинет <select aria-label="Кабинет календаря" className="min-w-0 max-w-64 rounded-lg border border-slate-200 bg-white px-2 py-1.5" value={selectedRoom} onChange={event => {setSelectedRoom(event.target.value);setSlotPreview(null)}}><option value="">Без кабинета</option>{rooms.map(room => <option key={room} value={room}>{room}</option>)}</select></label>
                    <span className="text-xs text-slate-500">Общие записи тоже учитываются.</span>
                </div>}
                {slotPreview && <div className="flex shrink-0 flex-wrap items-center gap-3 border-b border-emerald-200 bg-emerald-50 px-5 py-3 text-sm text-emerald-900">
                    <span className="flex-1">{slotPreview.source ? `Перенос: ${slotPreview.source.title} · ` : "Выбранное окно: "}{slotPreview.startAt.slice(0,10)} · {slotPreview.startAt.slice(11,16)}–{slotPreview.endAt.slice(11,16)} · {slotPreview.room || "Без кабинета"}{slotPreview.isAdditional ? " · дополнительный сеанс вне курса" : ""}. {isWeekLoading ? "Проверяем занятость…" : previewStillAvailable ? "Зелёные зоны — предварительно доступное время. Требуется проверка при сохранении." : "Окно больше не доступно или расписание не загружено."}</span>
                    <button type="button" className="rounded-lg border border-emerald-300 px-3 py-1.5" onClick={() => {openSearch({source:slotPreview.source,room:slotPreview.room,start:new Date(slotPreview.startAt),patientNumber:slotPreview.patientNumber,courseKey:slotPreview.courseKey,courseIdentity:slotPreview.courseIdentity,planId:slotPreview.planId,planDate:slotPreview.planDate,requireExplicitCourseSelection:slotPreview.requireExplicitCourseSelection});setSlotPreview(null)}}>Другие окна</button>
                    <button type="button" disabled={!previewStillAvailable} className="rounded-lg bg-blue-600 px-3 py-1.5 font-medium text-white disabled:opacity-50" onClick={() => chooseSlot(slotPreview)}>Выбрать время</button>
                    <button type="button" aria-label="Убрать подсветку" onClick={() => setSlotPreview(null)}>×</button>
                </div>}
                <div className="min-h-0 flex-1 overflow-hidden" id="calendar-appointments-panel" role={viewMode !== "rooms" && patientFilterOptions.length > 0 ? "tabpanel" : undefined} aria-labelledby={viewMode !== "rooms" && patientFilterOptions.length > 0 ? patientFilterTabId(selectedPatientOption?.key ?? "all") : undefined} tabIndex={patientFilterOptions.length > 0 ? 0 : undefined}>
                    <div className="h-full w-full"><div className="flex h-full flex-col">
                        {viewMode !== "rooms" && !storageError && !isWeekLoading && state.visibleAppointments.length === 0 && <p className="border-b border-slate-200 bg-slate-50 px-5 py-2 text-sm text-slate-600" role="status">{selectedPatientOption === null ? "На выбранной неделе нет сохранённых записей. Проверьте дату или назначьте процедуры пациенту." : `Для фильтра «${selectedPatientOption.label}» нет записей на выбранной неделе.`}</p>}
                        <div className="min-h-0 flex-1">
                            {isWeekLoading || storageError === "read" ? <div className="flex min-h-40 flex-col items-start justify-center gap-3 p-6 text-sm text-slate-600" role={storageError === "read" ? "alert" : "status"}>
                                <p>{storageError === "read" ? "Не удалось загрузить записи календаря. Данные предыдущей недели скрыты, чтобы не показать их как актуальные." : "Загружаем записи календаря…"}</p>
                                {storageError === "read" && <button type="button" className="rounded-lg border border-slate-300 px-3 py-2 font-medium text-slate-700 hover:bg-slate-50" onClick={() => {setStorageError(null);setReloadVersion(version => version + 1)}}>Повторить загрузку</button>}
                            </div> : isRoomOverview ? <WeekRoomGrid
                                date={selectedDate} appointments={appointments} rooms={rooms} workWeek={calendarSettings.workWeek}
                                onSelectRoom={(room, day) => {setSelectedRoom(room);setSlotPreview(null);if(day){setSelectedDate(day);setSelectedDay(day)}}}
                                onSelectAppointment={appointment => setDialog({initialStartAt:appointment.startAt,appointment})}
                                onFindSlot={(room, day, startAt, endAt) => openSearch({room,start:new Date(startAt || day),duration:Math.max(calendarSettings.timeStepMinutes,Math.floor(Math.min(50,(new Date(endAt).getTime()-new Date(startAt).getTime())/60000)/calendarSettings.timeStepMinutes)*calendarSettings.timeStepMinutes),...selectedPatientContext})}
                            /> : viewMode === "agenda" ? <WeekPatientGrid
                                date={selectedDate} appointments={state.visibleAppointments} workWeek={calendarSettings.workWeek} relaxingProcedureIds={relaxingProcedureIds}
                                onSelectAppointment={appointment => setDialog({initialStartAt:appointment.startAt,appointment})}
                                onSelectDay={day => {setSelectedDate(day);setSelectedDay(day);setViewMode("day")}}
                            /> : <WeekGrid
                                appointments={viewMode === "rooms" ? roomAppointments : state.visibleAppointments}
                                highlightedSlot={previewStillAvailable ? slotPreview : null}
                                availableIntervals={possibleIntervals}
                                relaxingProcedureIds={relaxingProcedureIds}
                                currentTime={currentTime}
                                date={selectedDate}
                                selectedDay={selectedDay}
                                onSelectAppointment={appointment => setDialog({initialStartAt:appointment.startAt,appointment})}
                                onAssignProcedure={appointment => router.push(`/schedule/patients${appointment.patientNumber ? `?patient=${appointment.patientNumber}` : ""}`)}
                                onMoveAppointment={handleMoveAppointment}
                                onInvalidSelection={message => notify.warning("Не удалось выбрать время",message)}
                                timeStepMinutes={calendarSettings.timeStepMinutes}
                                displayStartHour={slotPreview ? Math.min(calendarSettings.displayStartHour,new Date(slotPreview.startAt).getHours()) : calendarSettings.displayStartHour}
                                displayEndHour={slotPreview ? Math.max(calendarSettings.displayEndHour,slotPreview.endAt.slice(0,10) !== slotPreview.startAt.slice(0,10) ? 24 : Math.ceil((new Date(slotPreview.endAt).getHours()*60+new Date(slotPreview.endAt).getMinutes())/60)) : calendarSettings.displayEndHour}
                                workWeek={calendarSettings.workWeek} viewportRef={viewportRef} contentRef={contentRef}
                                onSelectTime={(date,endAt,anchor) => {
                                    if (viewMode === "rooms") {openSearch({room:selectedRoom ?? undefined,start:date,duration:endAt ? Math.round((endAt.getTime()-date.getTime())/60000) : undefined,...selectedPatientContext});return}
                                    setSelectedDay(date)
                                    setDialog({initialStartAt:formatDateTimeLocal(date),initialEndAt:endAt ? formatDateTimeLocal(endAt) : undefined,initialPatientNumber:selectedPatientContext.patientNumber,initialCourseKey:selectedPatientContext.courseKey,initialCourseIdentity:selectedPatientContext.courseIdentity,initialPlanId:selectedPatientContext.planId,requireExplicitCourseSelection:selectedPatientContext.requireExplicitCourseSelection,anchor})
                                }}
                                onSelectDay={day => {setSelectedDay(day);setSelectedDate(day)}}
                                viewMode={viewMode === "rooms" ? "week" : viewMode}
                            />}
                        </div>
                    </div></div>
                </div>
                <AppointmentDialog
                    appointment={dialog?.appointment} copyFrom={dialog?.copyFrom} appointments={appointments} procedures={procedures}
                    patientCourses={patientCourses} patientCoursesLoading={patientCoursesLoading} patientCoursesError={patientCoursesError}
                    onRetryPatientCourses={() => setPatientCoursesReloadVersion(version => version + 1)} patientNumbers={assignablePatientNumbers}
                    timeStepMinutes={calendarSettings.timeStepMinutes} workWeek={calendarSettings.workWeek}
                    initialStartAt={dialog?.initialStartAt ?? formatDateTimeLocal(currentTime ?? selectedDay)} initialEndAt={dialog?.initialEndAt}
                    initialEntryMode={dialog?.initialEntryMode}
                    initialIsAdditional={dialog?.initialIsAdditional}
                    initialRoom={dialog?.initialRoom} initialProcedureId={dialog?.initialProcedureId} initialPatientNumber={dialog?.initialPatientNumber} initialCourseKey={dialog?.initialCourseKey}
                    initialCourseIdentity={dialog?.initialCourseIdentity} initialPlanId={dialog?.initialPlanId}
                    requireExplicitCourseSelection={dialog?.requireExplicitCourseSelection} anchor={dialog?.anchor}
                    onClose={() => setDialog(null)} onDelete={handleDelete} onDuplicate={handleDuplicate}
                    onFindMove={appointment => openSearch({source:appointment,room:appointment.room,start:new Date(appointment.startAt)})}
                    onSave={handleSave} onAddCourseSession={handleAddCourseSession} open={dialog !== null}
                />
                {pendingMove && <AppointmentMoveDialog appointment={pendingMove.appointment} startAt={pendingMove.startAt} endAt={pendingMove.endAt} pending={isMovingAppointment} onClose={() => setPendingMove(null)} onConfirm={() => void confirmMoveAppointment()}/>}
                {availabilitySearch && <AvailabilityDialog
                    open={true} startDate={availabilitySearch.start ?? selectedDate} now={currentTime ?? new Date()} settings={calendarSettings}
                    rooms={rooms} procedures={procedures} proceduresLoading={proceduresLoading} proceduresError={proceduresError} patientCourses={patientCourses} patientCoursesLoading={patientCoursesLoading} patientCoursesError={patientCoursesError}
                    onRetryPatientCourses={() => setPatientCoursesReloadVersion(version => version + 1)}
                    initialRoom={availabilitySearch.room} initialDuration={availabilitySearch.duration}
                    initialPatientNumber={availabilitySearch.patientNumber} initialPlanId={availabilitySearch.planId}
                    initialCourseKey={availabilitySearch.courseKey} initialCourseIdentity={availabilitySearch.courseIdentity}
                    initialPlanDate={availabilitySearch.planDate} requireExplicitCourseSelection={availabilitySearch.requireExplicitCourseSelection} source={availabilitySearch.source}
                    onClose={() => setAvailabilitySearch(null)} onShowSlot={showSlot}
                    onSelectSlot={(startAt,endAt,room,patientNumber,procedureId,patientContext) => {
                        chooseSlot({startAt,endAt,room,procedureId,patientNumber,courseKey:patientContext?.courseKey,courseIdentity:patientContext?.courseIdentity,planId:patientContext?.planId,planDate:patientContext?.planDate,arrivalDate:patientContext?.arrivalDate,departureDate:patientContext?.departureDate,isAdditional:patientContext?.isAdditional,requireExplicitCourseSelection:patientContext?.requireExplicitCourseSelection,source:availabilitySearch.source})
                    }}
                />}
                <AdditionalSessionConfirmationDialog slot={pendingAdditionalSession} onCancel={cancelAdditionalSession} onConfirm={confirmAdditionalSession}/>
                <ClearScheduleDialog open={clearDialogOpen} pending={isClearingSchedule} onClose={() => setClearDialogOpen(false)} onConfirm={() => void handleClearSchedule()}/>
            </main>
        </div>
    </>
}
