"use client"

import {useEffect, useState} from "react"
import {requestBackend} from "@/shared/api/backend-client"
import {Button} from "@/shared/ui/shadcn/button"
import {DatePicker} from "@/shared/ui/shadcn/date-picker"
import {Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle} from "@/shared/ui/shadcn/dialog"
import {Input} from "@/shared/ui/shadcn/input"
import {Label} from "@/shared/ui/shadcn/label"

type Summary = {
    planId: string
    name: string
    date: string
    createdAt?: string
    patientNumbers: number[]
    arrivalDate: string
    departureDate: string
    scheduledCount: number
}

const formatDate = (date: string) => date ? date.split("-").reverse().join(".") : "Не указан"
const formatCreatedAt = (value?: string) => value ? new Date(value).toLocaleString("ru-RU", {dateStyle: "short", timeStyle: "short", timeZone: "Asia/Omsk"}) : "Дата создания не указана"

export function CourseIndexDialog({currentDate, currentPlanId, onClose, onSelect, onCreate}: {
    currentDate: string
    currentPlanId: string
    onClose: () => void
    onSelect: (planId: string, patient?: number) => Promise<boolean>
    onCreate: (date: string, name: string) => Promise<boolean>
}) {
    const [items,setItems] = useState<Summary[] | null>(null)
    const [error,setError] = useState(false)
    const [attempt,setAttempt] = useState(0)
    const [search,setSearch] = useState("")
    const [busy,setBusy] = useState(false)
    const [createOpen,setCreateOpen] = useState(false)
    const [newName,setNewName] = useState("")
    const [newDate,setNewDate] = useState(currentDate)
    const [createError,setCreateError] = useState("")

    useEffect(() => {
        let active = true
        requestBackend<Summary[]>("/v1/day-plans/index","GET",undefined,{notifyOnError:false})
            .then(result => {if(active) {setItems(result ?? []);setError(false)}})
            .catch(() => {if(active) setError(true)})
        return () => {active = false}
    },[attempt])

    const query = search.trim()
    const number = /^\d+$/.test(query) ? Number(query) : undefined
    const dateQuery = /^\d{2}\.\d{2}\.\d{4}$/.test(query) ? query.split(".").reverse().join("-") : query
    const filtered = (items ?? []).filter(item => !query || (number !== undefined
        ? item.patientNumbers.includes(number)
        : [item.name,item.date,item.createdAt ?? "",item.arrivalDate,item.departureDate,formatDate(item.date),formatDate(item.arrivalDate),formatDate(item.departureDate),formatCreatedAt(item.createdAt)]
            .some(value => value.toLocaleLowerCase("ru").includes(query.toLocaleLowerCase("ru")))
            || (/^\d{4}-\d{2}-\d{2}$/.test(dateQuery) && item.arrivalDate <= dateQuery && item.departureDate >= dateQuery)))

    const select = async (item: Summary) => {
        if (busy) return
        setBusy(true)
        try {if (await onSelect(item.planId,number)) onClose()}
        finally {setBusy(false)}
    }

    const create = async () => {
        const name = newName.trim()
        if (busy || !name || name.length > 160 || !newDate) return
        setBusy(true)
        setCreateError("")
        try {
            if (await onCreate(newDate,name)) onClose()
            else setCreateError("Не удалось создать план. Проверьте данные и повторите попытку.")
        } catch {
            setCreateError("Не удалось создать план. Проверьте соединение и повторите попытку.")
        } finally {
            setBusy(false)
        }
    }

    return <Dialog open onOpenChange={open => {if(!open && !busy) onClose()}}>
        <DialogContent className="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden rounded-2xl p-0 sm:max-w-[760px]">
            <DialogHeader className="shrink-0 border-b border-slate-200 px-5 py-5 pr-12">
                <DialogTitle>Планы лечения</DialogTitle>
                <DialogDescription>Каждый план имеет собственный идентификатор. Дата создания и дата лечения используются только для поиска, а не для выбора курса.</DialogDescription>
            </DialogHeader>
            <div className="shrink-0 space-y-3 border-b border-slate-100 p-4">
                <div className="flex flex-wrap gap-2">
                    <Input aria-label="Поиск плана" className="min-w-0 flex-1" placeholder="Название, номер пациента или дата" value={search} onChange={event => setSearch(event.target.value)} />
                    <Button type="button" variant={createOpen ? "outline" : "default"} disabled={busy} onClick={()=>{setCreateOpen(value=>!value);setCreateError("")}}>{createOpen ? "Отмена" : "Новый план"}</Button>
                </div>
                {createOpen && <div className="grid gap-3 rounded-xl border border-blue-100 bg-blue-50/50 p-3 sm:grid-cols-[minmax(0,1fr)_180px_auto] sm:items-end">
                    <Label className="grid gap-1.5 text-sm">Название плана
                        <Input autoFocus maxLength={160} placeholder="Например, Курс пациента №7 — повторный" value={newName} onChange={event=>setNewName(event.target.value)}/>
                    </Label>
                    <Label className="grid gap-1.5 text-sm">Дата плана
                        <DatePicker ariaLabel="Дата нового плана" className="h-10 w-full" dateKey={newDate} onChange={setNewDate} disabled={busy}/>
                    </Label>
                    <Button type="button" disabled={busy || !newName.trim()} onClick={()=>void create()}>{busy ? "Создаём…" : "Создать и открыть"}</Button>
                    {createError && <p role="alert" className="text-xs text-red-700 sm:col-span-3">{createError}</p>}
                    <p className="text-xs text-slate-500 sm:col-span-3">Можно создать несколько независимых планов на одну дату. Существующие курсы не будут объединены.</p>
                </div>}
            </div>
            <div className="min-h-0 flex-1 space-y-2 overflow-y-auto p-4">
                {error ? <div role="alert" className="space-y-3 text-sm text-slate-600"><p>Не удалось загрузить список планов.</p><Button variant="outline" onClick={()=>{setError(false);setItems(null);setAttempt(value=>value+1)}}>Повторить</Button></div>
                    : items === null ? <p role="status" className="py-6 text-center text-sm text-slate-500">Загружаем планы…</p>
                    : filtered.length === 0 ? <p className="py-6 text-center text-sm text-slate-500">Планы не найдены.</p>
                    : filtered.map(item => <button key={item.planId} type="button" disabled={busy} onClick={()=>void select(item)} className="flex w-full items-center justify-between gap-3 rounded-xl border border-slate-200 p-3 text-left hover:border-blue-300 hover:bg-blue-50/50 disabled:opacity-50">
                        <span className="min-w-0 flex-1">
                            <span className="flex flex-wrap items-center gap-2"><span className="text-sm font-semibold text-slate-900">{item.name || "План лечения"}</span>{item.planId === currentPlanId && <span className="rounded-full bg-blue-100 px-2 py-0.5 text-[11px] font-medium text-blue-700">Открыт</span>}</span>
                            <span className="mt-1 block text-xs text-slate-600">Дата плана: {formatDate(item.date)} · Создан: {formatCreatedAt(item.createdAt)}</span>
                            <span className="mt-1 block text-xs text-slate-600">Период лечения: {formatDate(item.arrivalDate)} — {formatDate(item.departureDate)}</span>
                            <span className="mt-1 block text-xs text-slate-500">Пациенты: {item.patientNumbers.join(", ") || "нет"} · Сеансов: {item.scheduledCount}</span>
                        </span>
                        <span className="shrink-0 text-xs font-medium text-blue-700">Открыть →</span>
                    </button>)}
            </div>
            <div className="shrink-0 border-t border-slate-200 p-4 text-right"><Button variant="ghost" onClick={onClose} disabled={busy}>Закрыть</Button></div>
        </DialogContent>
    </Dialog>
}
