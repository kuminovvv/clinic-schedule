import {connection} from "next/server"
import {redirect} from "next/navigation"
import {SchedulePatientsRoute} from "./schedule-patients-route"

export const ProceduresRouteContent = async ({searchParams}: {searchParams: PageProps<"/schedule/procedures">["searchParams"]}) => {
  const params = await searchParams
  if (params.date !== undefined || params.planId !== undefined) redirect("/schedule/procedures")
  await connection()
  return <SchedulePatientsRoute tab="procedures"/>
}
