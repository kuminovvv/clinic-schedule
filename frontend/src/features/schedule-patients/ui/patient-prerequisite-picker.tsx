import {useState} from "react"
import type {Procedure} from "@/entities/procedure"
import type {PatientPlan} from "../model/types"
import {Button} from "@/shared/ui/shadcn/button"
import {Checkbox} from "@/shared/ui/shadcn/checkbox"
import {ArrowDown01StandardIcon, Tick01StrokeRoundedIcon} from "@/shared/lib/icons"
import {Popover, PopoverTrigger, PopoverPortal, PopoverPositioner, PopoverContent} from "@/shared/ui/shadcn/popover"

type PatientPrerequisitePickerProps = {
  plan: PatientPlan
  procedure: Procedure
  options: Procedure[]
  onChangeAction: (value: string | string[] | null) => void
}

const PREPARATION_MODES = ["catalog", "none"] as const

export const PatientPrerequisitePicker = (props: PatientPrerequisitePickerProps) => {
  const {
    plan,
    procedure,
    options,
    onChangeAction,
  } = props
  const id = procedure.id
  const explicit = Object.prototype.hasOwnProperty.call(plan.procedurePrerequisiteOverrides ?? {}, id)
  const single = plan.procedurePrerequisiteOverrides?.[id]
  const alternatives = plan.procedurePrerequisiteAlternatives?.[id]
  const current = alternatives ?? (single ? [single] : [])
  const mode = alternatives?.length || single ? "custom" : explicit ? "none" : "catalog"
  const catalogName = options.find(p => p.id === procedure.defaultPrerequisiteId)?.name ?? "не требуется"
  const name = (id: string) => options.find(p => p.id === id)?.name ?? "Недоступная процедура"
  const summary = mode === "custom" ? current.map(name).join(" или ") : mode === "none" ? "Не требуется" : `По каталогу: ${catalogName}`
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<string[]>([])
  const [draftMode, setDraftMode] = useState<"catalog" | "none" | "custom">("catalog")

  const changeOpen = (next: boolean) => {
    if (next) {
      setDraft(current)
      setDraftMode(mode)
    }
    setOpen(next)
  }
  const apply = () => {
    if (draftMode === "custom" && draft.length === 0) return
    onChangeAction(draftMode === "catalog" ? "catalog" : draftMode === "none" ? null : draft.length === 1 ? draft[0] : draft)
    setOpen(false)
  }
  return <Popover open={open} onOpenChange={changeOpen}>
    <PopoverTrigger aria-label={`Расслабляющие процедуры перед ${procedure.name}`} title={summary}
      className="flex h-8 w-full items-center justify-between gap-2 rounded-md border border-input bg-background px-2 text-left text-xs text-foreground hover:bg-muted sm:max-w-80">
      <span className="truncate">{summary}</span><ArrowDown01StandardIcon aria-hidden="true" className="size-4 shrink-0"/>
    </PopoverTrigger>
    <PopoverPortal>
      <PopoverPositioner sideOffset={4} align="start">
        <PopoverContent aria-label={`Подготовка перед ${procedure.name}`} className="w-[min(22rem,calc(100vw-2rem))] p-3">
          <div className="mb-2 text-xs text-muted-foreground">Перед каждым сеансом нужна одна из выбранных процедур в тот же день.</div>
          <div className="space-y-1">
            {PREPARATION_MODES.map(value => <button key={value} type="button"
              className={`flex w-full items-center gap-2 rounded-md px-2 py-2 text-left text-sm ${draftMode === value ? "bg-accent text-accent-foreground" : "hover:bg-muted"}`}
              aria-pressed={draftMode === value} onClick={() => {setDraftMode(value); setDraft([])}}>
              <span aria-hidden="true" className="flex size-4 shrink-0 items-center justify-center">{draftMode === value && <Tick01StrokeRoundedIcon aria-hidden="true" className="size-4"/>}</span>
              {value === "catalog" ? `По каталогу: ${catalogName}` : "Не требуется (для этого пациента)"}
            </button>)}
            <div className="border-t pt-2">
              {options.map(option => <label key={option.id} className="flex cursor-pointer items-center gap-2 rounded-md px-2 py-2 hover:bg-muted">
                <Checkbox aria-label={option.name} checked={draftMode === "custom" && draft.includes(option.id)} onCheckedChange={checked => {
                  setDraftMode("custom")
                  setDraft(old => checked ? [...new Set([...old, option.id])] : old.filter(id => id !== option.id))
                }}/>
                <span>{option.name}</span>
              </label>)}
            </div>
          </div>
          <div className="mt-3 flex justify-end gap-2">
            <Button size="sm" variant="outline" type="button" onClick={() => setOpen(false)}>Отмена</Button>
            <Button size="sm" type="button" onClick={apply} disabled={draftMode === "custom" && !draft.length}>Применить</Button>
          </div>
        </PopoverContent>
      </PopoverPositioner>
    </PopoverPortal>
  </Popover>
}
