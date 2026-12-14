"use client"

import {useEffect, useState} from "react"
import type {Procedure} from "@/entities/procedure"
import {getClientData} from "@/shared/api/backend-client"

export const useCalendarProcedures = () => {
  const [procedures, setProcedures] = useState<Procedure[]>([])
  const [isLoading, setIsLoading] = useState(true)
  const [hasError, setHasError] = useState(false)
  useEffect(() => {
    let active = true
    const refresh = async () => {
      try {
        const procedures = await getClientData<Procedure[]>("/v1/procedures")
        if (active) {
          setProcedures(procedures)
          setHasError(false)
        }
      } catch {
        if (active) setHasError(true)
      } finally {
        if (active) setIsLoading(false)
      }
    }
    const onVisibility = () => { if (document.visibilityState === "visible") void refresh() }
    void refresh()
    window.addEventListener("focus", refresh)
    document.addEventListener("visibilitychange", onVisibility)
    return () => {
      active = false
      window.removeEventListener("focus", refresh)
      document.removeEventListener("visibilitychange", onVisibility)
    }
  }, [])
  return {procedures, isLoading, hasError}
}
