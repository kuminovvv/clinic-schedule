import {useEffect, useState} from "react"
import type {Appointment} from "@/entities/appointment"
import {requestBackend} from "@/shared/api/backend-client"
import {addDays, formatDateKey, startOfWeek} from "@/shared/lib/calendar-date"

export const useDraftWeek = (date: Date, revision: number) => {
  const start = startOfWeek(date)
  const from = formatDateKey(start)
  const to = formatDateKey(addDays(start, 7))
  const key = from + ":" + revision
  const [loaded, setLoaded] = useState<{key: string; appointments?: Appointment[]}>()
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    let current = true
    requestBackend<Appointment[]>(`/v1/appointments?from=${from}&to=${to}`, "GET", undefined, {notifyOnError: false})
      .then(items => {if (current) setLoaded({key, appointments: Array.isArray(items) ? items : undefined})})
      .catch(() => {if (current) setLoaded({key})})
    return () => {current = false}
  }, [from, to, key, attempt])
  return {
    appointments: loaded?.key === key ? loaded.appointments : undefined,
    isLoading: loaded?.key !== key,
    hasError: loaded?.key === key && !loaded.appointments,
    retry: () => {setLoaded(undefined); setAttempt(value => value + 1)},
  }
}
