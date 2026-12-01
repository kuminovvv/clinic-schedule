import type {Appointment} from "@/entities/appointment"
import type {ScheduleDraft} from "@/shared/api/schedule-draft"

export const composeDraftCalendar = (draft: ScheduleDraft, published: Appointment[]): Appointment[] => {
  const protectedIds = new Set(draft.protectedIds)
  const external = published.filter(item => {
    // Match the exact tentative deletion used by the server, including legacy
    // unlinked auto-generated records on the course's source date.
    const belongsToCourse = item.sourcePlanDate === draft.date || (!item.sourcePlanDate && item.startAt.slice(0, 10) === draft.date)
    return protectedIds.has(item.id) || !belongsToCourse || !item.generatedByPlanner || item.manuallyModified
  }).map(item => protectedIds.has(item.id) ? {...item, sourcePlanDate: draft.date} : item)
  return [...external, ...draft.result.appointments]
}
