import {ProceduresRouteContent} from "@/features/schedule-patients/ui/procedures-route-content"

const ScheduleProceduresRoutePage = ({searchParams}: PageProps<"/schedule/procedures">) => (
  <ProceduresRouteContent searchParams={searchParams}/>
)

export default ScheduleProceduresRoutePage
