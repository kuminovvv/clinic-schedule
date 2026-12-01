import Link from "next/link"
import {getServerData, isDateKey} from "@/shared/api/backend"
import type {CalendarSettings} from "@/entities/calendar-settings"
import type {Procedure} from "@/entities/procedure"
import {DraftWorkspace} from "./draft-workspace"

export const DraftRouteContent = async (props: {searchParams: PageProps<"/schedule/draft">["searchParams"]}) => {
  const {searchParams} = props
  const params = await searchParams
  if (!isDateKey(params.date)) return <main className="container mx-auto space-y-3 p-4">
    <h1 className="text-xl font-semibold">Не указана дата черновика</h1>
    <Link href="/" className="underline">Вернуться в календарь</Link>
  </main>
  const date = params.date
  const context = await Promise.all([
    getServerData<CalendarSettings>("/v1/calendar-settings"),
    getServerData<Procedure[]>("/v1/procedures"),
  ]).catch(() => null)
  return <DraftWorkspace key={date} date={date} settings={context?.[0]} procedures={context?.[1]}/>
}
