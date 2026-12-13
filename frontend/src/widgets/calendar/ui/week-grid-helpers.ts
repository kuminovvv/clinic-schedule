import type {Appointment} from "@/entities/appointment"

export type DragPreview = {
    appointmentId: string
    dayKey: string
    start: Date
    end: Date
    left: number
    top: number
    width: number
    height: number
}

export type AppointmentMove = {
    appointmentId: string
    pointerId: number
    initialX: number
    initialY: number
    grabOffsetMinutes: number
    mode: "move" | "resize-start" | "resize-end"
    hasMoved: boolean
    openOnClick: boolean
}

export const timeLabel = (date: Date) =>
    `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`

export const layoutOverlappingAppointments = (appointments: Appointment[]) => {
    const sortedAppointments = [...appointments].sort(
        (first, second) => new Date(first.startAt).getTime() - new Date(second.startAt).getTime(),
    )
    const layouts = new Map<string, {column: number; columns: number; groupId: string}>()
    const crowdedGroups: {id: string; appointments: Appointment[]; start: Date; end: Date}[] = []
    let group: Appointment[] = []
    let groupEnd = 0

    const placeGroup = () => {
        const columnEnds: number[] = []
        const placements: {id: string; column: number}[] = []

        group.forEach((appointment) => {
            const start = new Date(appointment.startAt).getTime()
            const end = new Date(appointment.endAt).getTime()
            let column = columnEnds.findIndex((columnEnd) => columnEnd <= start)
            if (column === -1) column = columnEnds.length
            columnEnds[column] = end
            placements.push({id: appointment.id, column})
        })

        const groupId = group[0].id
        placements.forEach(({id, column}) =>
            layouts.set(id, {column, columns: columnEnds.length, groupId}),
        )
        if (columnEnds.length >= 4) {
            crowdedGroups.push({
                id: groupId,
                appointments: [...group],
                start: new Date(group[0].startAt),
                end: new Date(Math.max(...group.map((item) => new Date(item.endAt).getTime()))),
            })
        }
        group = []
    }

    sortedAppointments.forEach((appointment) => {
        const start = new Date(appointment.startAt).getTime()
        const end = new Date(appointment.endAt).getTime()
        if (group.length > 0 && start >= groupEnd) placeGroup()
        group.push(appointment)
        groupEnd = Math.max(groupEnd, end)
    })
    if (group.length > 0) placeGroup()

    return {layouts, crowdedGroups}
}
