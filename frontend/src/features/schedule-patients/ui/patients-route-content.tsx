import {connection} from "next/server"
import {redirect} from "next/navigation"
import {SchedulePatientsRoute} from "./schedule-patients-route"

export const PatientsRouteContent = async ({searchParams}: {searchParams: PageProps<"/schedule/patients">["searchParams"]}) => {
  const params = await searchParams
  const patientNumber = typeof params.patient === "string" && /^[1-9]\d*$/.test(params.patient)
    ? Number(params.patient) : undefined
  if (params.date !== undefined || params.planId !== undefined) {
    redirect(`/schedule/patients${patientNumber === undefined ? "" : `?patient=${patientNumber}`}`)
  }
  await connection()
  return <SchedulePatientsRoute selectedPatientNumber={patientNumber} tab="patients"/>
}
