"use client"

import {Tooltip, TooltipContent, TooltipTrigger} from "@/shared/ui/shadcn/tooltip"

const COLUMN_HELP = {
  duration: {
    label: "Время, мин",
    description: "Время самой процедуры без переодевания и подготовки. По умолчанию 30 минут.",
  },
  preparation: {
    label: "Подгот., мин",
    description: "Суммарное время перед и после процедуры, например 10 минут до и 10 минут после. По умолчанию 20 минут. Планировщик резервирует время процедуры плюс подготовку.",
  },
  interval: {
    label: "Перерыв, дн.",
    description: "Сколько полных дней должно пройти между сеансами одной процедуры у пациента. Значение 0 разрешает проводить её каждый день, но не дважды в один день.",
  },
  weekly: {
    label: "В неделю",
    description: "Максимальное количество сеансов за любые 7 последовательных дней (от 1 до 7). Этот предел соблюдается независимо от общего числа сеансов на курс.",
  },
  sessions: {
    label: "На курс",
    description: "Начальное число сеансов новой процедуры в плане пациента (от 1 до 365), но не больше длительности пребывания в днях. Не зависит от недельного предела. Уже назначенные пациентам процедуры не изменятся.",
  },
  relaxing: {
    label: "Расслабл.",
    description: "Признак расслабляющей процедуры. Для пациента высокой тяжести её можно назначить обязательной перед выбранными сложными процедурами. Сеансы размещаются раньше связанных сложных и выделяются бирюзовым цветом в календаре.",
  },
  optional: {
    label: "Дополн.",
    description: "Все сеансы этой процедуры необязательны. Назначенному пациенту они добавляются только в свободные окна между обязательными процедурами; количество на курс является верхним пределом.",
  },
  prerequisite: {
    label: "Перед сеансом",
    description: "Для сложной процедуры можно выбрать расслабляющую подготовку. При назначении пациенту с высокой тяжестью она добавится автоматически и пройдёт в тот же день перед сложной процедурой. Для отдельного пациента правило можно изменить.",
  },
  room: {
    label: "Кабинет",
    description: "Необязательный кабинет процедуры, например 101 или Массажный. Если оставить пустым, процедура доступна по общему графику организации. При указании кабинета он не может быть занят двумя пациентами одновременно.",
  },
} as const

type HelpField = keyof typeof COLUMN_HELP

export const ProcedureColumnHelp = (props: {field: HelpField}) => {
  const {field} = props
  const {label, description} = COLUMN_HELP[field]

  return (
    <Tooltip>
      <TooltipTrigger
        aria-label={`Пояснение: ${label}`}
        className="inline-flex min-h-7 min-w-0 max-w-full flex-wrap items-center gap-x-1 gap-y-0.5 text-left text-xs font-medium leading-tight text-muted-foreground outline-none focus-visible:rounded-sm focus-visible:ring-2 focus-visible:ring-ring"
        type="button"
      >
        <span>{label}</span>
        <span aria-hidden="true" className="inline-flex size-4 shrink-0 items-center justify-center rounded-full border border-border text-[10px] leading-none text-muted-foreground">?</span>
      </TooltipTrigger>
      <TooltipContent align="start" className="max-w-[min(18rem,calc(100vw-2rem))] text-left leading-relaxed" side="bottom" sideOffset={6}>
        {description}
      </TooltipContent>
    </Tooltip>
  )
}
