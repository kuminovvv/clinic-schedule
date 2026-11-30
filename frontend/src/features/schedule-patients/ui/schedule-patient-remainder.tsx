import type {UnscheduledDetail} from "@/shared/api/schedule-feedback"
import {ScheduleMissingProcedure} from "./schedule-missing-procedure"

type SchedulePatientRemainderProps = {
  patientNumber: number
  items: UnscheduledDetail[]
  missingCount: number
}

export const SchedulePatientRemainder = (props: SchedulePatientRemainderProps) => {
  const {
    patientNumber,
    items,
    missingCount,
  } = props
  return <details className="rounded-lg border">
    <summary className="cursor-pointer rounded-lg px-3 py-3 text-sm font-medium focus-visible:outline-2 focus-visible:outline-ring">
      Пациент {patientNumber} · не размещено {missingCount}
    </summary>
    <div className="space-y-3 border-t p-3">
      {items.map((item, index) => <ScheduleMissingProcedure item={item} key={`${item.procedureId ?? item.procedureName}-${index}`}/>)}
    </div>
  </details>
}
