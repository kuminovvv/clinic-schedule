"use client"

import Link from "next/link"
import type {CalendarSettings} from "@/entities/calendar-settings"
import type {Procedure} from "@/entities/procedure"
import {Button} from "@/shared/ui/shadcn/button"
import {useScheduleDraft} from "../model/use-schedule-draft"
import {DraftCalendar} from "./draft-calendar"

type DraftWorkspaceProps = {
  date: string
  settings?: CalendarSettings
  procedures?: Procedure[]
}

export const DraftWorkspace = (props: DraftWorkspaceProps) => {
  const {
    date,
    settings,
    procedures,
  } = props
  const controller = useScheduleDraft(date)
  const {state, isBusy, reload} = controller
  if (state.kind === "ready" && settings && procedures) {
    return <DraftCalendar key={state.draft.id} draft={state.draft} settings={settings} procedures={procedures} controller={controller}/>
  }
  const message = state.kind === "loading" ? "Загружаем черновик…"
    : state.kind === "missing" ? (state.uncertain ? "Черновик больше не найден. Возможно, последнее действие уже выполнено. Проверьте сохранённый календарь." : "Черновик не найден.")
    : state.kind === "unavailable" ? "Не удалось получить актуальную версию черновика. Редактирование остановлено."
    : "Не удалось загрузить каталог или настройки календаря."
  return <main className="container mx-auto space-y-4 p-4 text-foreground">
    <h1 className="text-xl font-semibold">Черновик расписания · {date.split("-").reverse().join(".")}</h1>
    <p role="status">{message}</p>
    <div className="flex flex-wrap gap-3">
      {state.kind !== "loading" && state.kind !== "missing" && <Button disabled={isBusy} onClick={() => settings && procedures ? void reload() : window.location.reload()}>Повторить загрузку</Button>}
      <Link className="inline-flex items-center underline" href={"/?date=" + date} prefetch={false}>Вернуться в календарь</Link>
    </div>
  </main>
}
