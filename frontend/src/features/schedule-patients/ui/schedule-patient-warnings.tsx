type SchedulePatientWarningsProps = {
  patient: number
  items: string[]
}

export const SchedulePatientWarnings = (props: SchedulePatientWarningsProps) => {
  const {
    patient,
    items,
  } = props
  return <details className="rounded-lg border">
    <summary className="cursor-pointer rounded-lg px-3 py-3 text-sm font-medium focus-visible:outline-2 focus-visible:outline-ring">Пациент {patient} · замечаний: {items.length}</summary>
    <ul className="space-y-2 border-t p-3 text-sm text-foreground">
      {items.map((warning, index) => <li className="whitespace-pre-line" key={index}>{warning}</li>)}
    </ul>
  </details>
}
