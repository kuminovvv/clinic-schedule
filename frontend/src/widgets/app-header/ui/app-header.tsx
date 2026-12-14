"use client"

import Link from "next/link"
import {usePathname} from "next/navigation"
import {useSyncExternalStore} from "react"
import {
    Calendar04StrokeRoundedIcon as Calendar04Icon,
    LayoutAlignLeftStrokeRoundedIcon as CatalogIcon,
    MagicWand01StrokeRoundedIcon as WandSparkles,
    Settings01StrokeRoundedIcon as Settings2,
    SidebarLeft01StrokeRoundedIcon as SidebarIcon,
} from "@/shared/lib/icons"
import {Tooltip, TooltipContent, TooltipProvider, TooltipTrigger} from "@/shared/ui/shadcn/tooltip"

const navigation = [
    {href: "/", label: "Расписание", description: "Календарь записей", Icon: Calendar04Icon},
    {href: "/schedule/patients", label: "Составить курс", description: "Планирование процедур", Icon: WandSparkles},
    {href: "/schedule/procedures", label: "Процедуры", description: "Каталог процедур", Icon: CatalogIcon},
    {href: "/settings", label: "Настройки", description: "Рабочее время и правила", Icon: Settings2},
]

const isNavigationItemActive = (pathname: string, href: string) => {
    if (href === "/") return pathname === "/"
    return pathname === href || (href === "/schedule/patients" && pathname === "/schedule")
}

const SIDEBAR_PREFERENCE_KEY = "clinic-schedule:sidebar-collapsed"
const SIDEBAR_CHANGE_EVENT = "clinic-schedule:sidebar-change"
let fallbackCollapsed: boolean | undefined

const getCollapsed = () => {
    if (fallbackCollapsed !== undefined) return fallbackCollapsed
    try {
        return window.localStorage.getItem(SIDEBAR_PREFERENCE_KEY) === "true"
    } catch {
        return false
    }
}

const subscribeCollapsed = (listener: () => void) => {
    window.addEventListener(SIDEBAR_CHANGE_EVENT, listener)
    window.addEventListener("storage", listener)
    return () => {
        window.removeEventListener(SIDEBAR_CHANGE_EVENT, listener)
        window.removeEventListener("storage", listener)
    }
}

const getServerCollapsed = () => false

export const AppHeader = () => {
    const pathname = usePathname()
    const collapsed = useSyncExternalStore(subscribeCollapsed, getCollapsed, getServerCollapsed)
    const toggleLabel = collapsed ? "Развернуть боковое меню" : "Свернуть боковое меню"
    const toggleSidebar = () => {
        const next = !collapsed
        try {
            window.localStorage.setItem(SIDEBAR_PREFERENCE_KEY, String(next))
            fallbackCollapsed = undefined
        } catch {
            // The preference remains available for this session without storage.
            fallbackCollapsed = next
        }
        window.dispatchEvent(new Event(SIDEBAR_CHANGE_EVENT))
    }

    return (
        <>
            <aside data-app-sidebar={collapsed ? "collapsed" : "expanded"} className="fixed inset-y-0 left-0 z-50 hidden w-(--app-sidebar-width) flex-col border-r border-slate-200/80 bg-white lg:flex">
                <TooltipProvider delay={250}>
                <Link aria-label="Clinic Schedule — расписание" className={`flex h-20 shrink-0 items-center gap-3 border-b border-slate-100 ${collapsed ? "justify-center" : "px-6"}`} href="/" title={collapsed ? "Clinic Schedule" : undefined}>
                    <span className="flex size-10 shrink-0 items-center justify-center rounded-[14px] bg-blue-600 text-white shadow-sm shadow-blue-600/20">
                        <Calendar04Icon aria-hidden="true" className="size-5"/>
                    </span>
                    <span className={collapsed ? "hidden" : "min-w-0"}>
                        <span className="block truncate text-[15px] font-semibold tracking-tight text-slate-950">Clinic Schedule</span>
                        <span className="mt-0.5 block text-[11px] text-slate-500">Рабочее пространство</span>
                    </span>
                </Link>
                <div className={collapsed ? "px-2 pt-5" : "px-4 pt-7"}>
                    {!collapsed && <p className="px-3 text-[10px] font-semibold uppercase tracking-[0.12em] text-slate-400">Работа</p>}
                    <nav aria-label="Основная навигация" className={`flex flex-col gap-1 ${collapsed ? "" : "mt-3"}`} id="app-primary-navigation">
                        {navigation.map((item) => {
                            const active = isNavigationItemActive(pathname, item.href)
                            const Icon = item.Icon
                            return (
                                <Tooltip key={item.href}>
                                    <TooltipTrigger disabled={!collapsed} render={
                                        <Link
                                            aria-label={item.label}
                                            aria-current={active ? "page" : undefined}
                                            className={`flex items-center rounded-xl transition-colors ${collapsed ? "justify-center py-2" : "gap-3 px-3 py-3"} ${active ? "bg-blue-50 text-blue-700" : "text-slate-600 hover:bg-slate-50 hover:text-slate-950"}`}
                                            href={item.href}
                                        >
                                            <span className={`flex size-9 shrink-0 items-center justify-center rounded-[10px] ${active ? "bg-white text-blue-600 shadow-sm" : "bg-slate-100 text-slate-500"}`}>
                                                <Icon aria-hidden="true" className="size-[18px]"/>
                                            </span>
                                            {!collapsed && <span className="min-w-0">
                                                <span className="block text-[13px] font-semibold">{item.label}</span>
                                                <span className={`mt-0.5 block text-[11px] ${active ? "text-blue-600/75" : "text-slate-400"}`}>{item.description}</span>
                                            </span>}
                                        </Link>
                                    }/>
                                    {collapsed && <TooltipContent side="right" sideOffset={10}>{item.label}</TooltipContent>}
                                </Tooltip>
                            )
                        })}
                    </nav>
                </div>
                <div className={`mt-auto border-t border-slate-100 py-3 ${collapsed ? "px-2" : "px-4"}`}>
                    {!collapsed && <div className="px-2 pb-3">
                        <p className="text-xs font-medium text-slate-600">Clinic Schedule</p>
                        <p className="mt-1 text-[11px] leading-5 text-slate-400">Планирование лечебных процедур</p>
                    </div>}
                    <Tooltip>
                        <TooltipTrigger
                            aria-controls="app-primary-navigation"
                            aria-expanded={!collapsed}
                            aria-label={toggleLabel}
                            className={`flex min-h-11 w-full cursor-pointer items-center rounded-xl text-slate-500 hover:bg-slate-100 hover:text-slate-900 ${collapsed ? "justify-center" : "gap-2 px-2"}`}
                            disabled={!collapsed}
                            onClick={toggleSidebar}
                            type="button"
                        >
                            <SidebarIcon aria-hidden="true" className={`size-5 shrink-0 ${collapsed ? "-scale-x-100" : ""}`}/>
                            {!collapsed && <span className="text-xs font-medium">Свернуть меню</span>}
                        </TooltipTrigger>
                        {collapsed && <TooltipContent side="right" sideOffset={10}>{toggleLabel}</TooltipContent>}
                    </Tooltip>
                </div>
                </TooltipProvider>
            </aside>

        </>
    )
}
