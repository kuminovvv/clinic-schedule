import {groupPatientWarnings} from "../model/generation-feedback"
import {SchedulePatientWarnings} from "./schedule-patient-warnings"

type ScheduleIssueGroupsProps = {warnings: string[]}

export const ScheduleIssueGroups = (props: ScheduleIssueGroupsProps) => {
  const {warnings} = props
  const {other, patients} = groupPatientWarnings(warnings)
  return <section aria-label="Предупреждения и замечания" className="space-y-2">
    <h3 className="font-medium text-foreground">Предупреждения и замечания · {warnings.length}</h3>
    {other.length > 0 && <ul className="space-y-2 rounded-lg border p-3 text-sm text-foreground">
      {other.map((warning, index) => <li className="whitespace-pre-line" key={index}>{warning}</li>)}
    </ul>}
    {patients.map(([patient, items]) => <SchedulePatientWarnings key={patient} patient={patient} items={items}/>)}
  </section>
}
