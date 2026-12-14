import type {UnscheduledDetail} from "./schedule-feedback"

export type ApiFailure = {
    status?: number
    reason?: string
    path: string
    method: string
    unscheduledDetails?: UnscheduledDetail[]
    unscheduledCount?: number
    searchStatus?: "complete" | "infeasible" | "search_exhausted"
    infeasibilityProof?: string
}

export type UserErrorMessage = {
    title: string
    description: string
    type: "error" | "warning"
}
