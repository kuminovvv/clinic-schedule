import {ProceduresRouteContent} from "@/features/schedule-patients/ui/procedures-route-content"

// Catalog and plan must be loaded together without stale cached data.
export const instant = false

const ScheduleProceduresRoutePage = ({searchParams}: PageProps<"/schedule/procedures">) => (
  <ProceduresRouteContent searchParams={searchParams}/>
)

export default ScheduleProceduresRoutePage
