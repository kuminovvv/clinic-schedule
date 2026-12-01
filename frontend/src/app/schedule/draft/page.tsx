import {DraftRouteContent} from "@/widgets/calendar/ui/draft-route-content"

export const instant = false

const DraftPage = (props: PageProps<"/schedule/draft">) => {
  const {searchParams} = props
  return <DraftRouteContent searchParams={searchParams}/>
}

export default DraftPage
