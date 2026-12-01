import Link from "next/link"
import type {DraftSummary} from "@/shared/api/schedule-draft"

type CalendarCourseStatusProps = {
  drafts?: DraftSummary[]
  incomplete?: DraftSummary[]
}

const displayDate = (date: string) => date.split("-").reverse().join(".")

export const CalendarCourseStatus = (props: CalendarCourseStatusProps) => {
  const {
    drafts,
    incomplete,
  } = props
  if (drafts?.length === 0 && incomplete?.length === 0) return null
  return <section aria-label="Состояние курсов" className="shrink-0 space-y-2 border-b bg-background px-4 py-2 text-sm text-foreground">
    {drafts === undefined && <p className="text-xs text-muted-foreground" role="status">Не удалось проверить наличие черновиков. Обновите страницу для повторной проверки.</p>}
    {incomplete === undefined && <p className="text-xs text-muted-foreground" role="status">Не удалось проверить полноту сохранённых курсов.</p>}
    {drafts?.length === 1 && <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <Link href={"/schedule/draft?date=" + drafts[0].date} prefetch={false} className="font-medium underline">Продолжить редактирование черновика</Link>
      <span className="text-xs text-muted-foreground">План {displayDate(drafts[0].date)} · осталось {drafts[0].unscheduledCount}</span>
    </div>}
    {drafts && drafts.length > 1 && <details>
      <summary className="cursor-pointer font-medium">Продолжить редактирование черновика · {drafts.length}</summary>
      <div className="max-h-28 space-y-1 overflow-y-auto pt-2">
        {drafts.map(item => <p key={item.date}>
          <Link className="underline" prefetch={false} href={"/schedule/draft?date=" + item.date}>План {displayDate(item.date)}</Link>
          {" · "}размещено {item.scheduledCount} из {item.scheduledCount + item.unscheduledCount}
        </p>)}
      </div>
    </details>}
    {incomplete && incomplete.length > 0 && <details className="rounded-md border border-amber-500/60 bg-amber-50 px-3 py-1 text-amber-950 dark:bg-amber-950 dark:text-amber-100" open={incomplete.length === 1 ? true : undefined}>
      <summary className="cursor-pointer font-medium">Сохранённое неполное расписание · {incomplete.length}</summary>
      <p className="text-xs">Остаток по последнему сохранению курса</p>
      <div className="max-h-28 space-y-1 overflow-y-auto pt-1">
        {incomplete.map(item => <p key={item.date}>
          <Link className="underline" href={"/?date=" + item.date} prefetch={false}>План {displayDate(item.date)}</Link>
          {" · "}размещено {item.scheduledCount} из {item.scheduledCount + item.unscheduledCount}, осталось {item.unscheduledCount}
        </p>)}
      </div>
    </details>}
  </section>
}
