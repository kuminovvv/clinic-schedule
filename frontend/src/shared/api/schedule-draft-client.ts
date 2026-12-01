import {BackendRequestError, requestBackend, sendBackendRequest} from "./backend-client"
import type {DraftSeed} from "./draft-placement"
import {draftPath, parseScheduleDraft, type ScheduleDraft} from "./schedule-draft"

const options = {notifyOnError: false}

export const loadScheduleDraft = async (date: string): Promise<ScheduleDraft | null> => {
  const path = draftPath + "?date=" + encodeURIComponent(date)
  try {
    const value = await requestBackend<unknown>(path, "GET", undefined, options)
    const draft = parseScheduleDraft(value, date)
    if (!draft) throw new BackendRequestError(200, "invalid response body", path)
    return draft
  } catch (error) {
    if (error instanceof BackendRequestError && error.status === 404) return null
    throw error
  }
}

export const createScheduleDraft = async (date: string, seed: DraftSeed): Promise<{draft: ScheduleDraft; resumed: boolean}> => {
  const path = "/v1/schedules/generate"
  // Existing work takes precedence over creating a new draft.
  const existing = await loadScheduleDraft(date)
  if (existing) return {draft: existing, resumed: true}
  try {
    const value = await sendBackendRequest<unknown>(path, "POST", {date, draft: seed}, options)
    const draft = parseScheduleDraft(value, date)
    if (!draft) throw new BackendRequestError(200, "invalid response body", path)
    return {draft, resumed: false}
  } catch (error) {
    // A concurrent create or lost response may have already created a draft.
    const recovered = await loadScheduleDraft(date)
    if (recovered) return {draft: recovered, resumed: true}
    throw error
  }
}
