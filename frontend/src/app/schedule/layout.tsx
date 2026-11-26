import {Suspense} from "react"

const ScheduleLayout = ({children}: LayoutProps<"/schedule">) => (
  <Suspense fallback={null}>{children}</Suspense>
)

export default ScheduleLayout
