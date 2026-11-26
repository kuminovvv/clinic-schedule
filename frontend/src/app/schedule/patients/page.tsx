import {PatientsRouteContent} from "@/features/schedule-patients/ui/patients-route-content"

const SchedulePatientsRoutePage = ({searchParams}: PageProps<"/schedule/patients">) => (
  <PatientsRouteContent searchParams={searchParams}/>
)

export default SchedulePatientsRoutePage
