import {PatientsRouteContent} from "@/features/schedule-patients/ui/patients-route-content"

// Keep the previous view visible until fresh patient data is ready.
export const instant = false

const SchedulePatientsRoutePage = ({searchParams}: PageProps<"/schedule/patients">) => (
  <PatientsRouteContent searchParams={searchParams}/>
)

export default SchedulePatientsRoutePage
