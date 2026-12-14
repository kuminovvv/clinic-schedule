import {formatDateTimeLocal} from "@/shared/lib/calendar-date"
import type {AvailableSlot} from "./availability"
import {roomKey} from "./availability"

export const durationOptions = [15, 20, 30, 40, 45, 50, 60, 75, 90, 120]
export const dayFormatter = new Intl.DateTimeFormat("ru-RU", {weekday: "short", day: "numeric", month: "short"})
export const controlClass = "h-10 w-full min-w-0 rounded-lg border border-slate-200 bg-white px-3 text-sm text-slate-800 outline-none focus:border-blue-400 focus:ring-2 focus:ring-blue-100"
export const roomValue = (room: string) => "room:" + roomKey(room)
export const roomLabel = (room: string) => room || "Без кабинета"
export const intervalLabel = (slot: AvailableSlot) => formatDateTimeLocal(slot.start).slice(11) + "–" + formatDateTimeLocal(slot.end).slice(11)
