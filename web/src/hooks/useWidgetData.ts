import { useEffect, useRef, useState } from 'react'
import { api, type WidgetConfig } from '../api/client'
import { shownQuery } from '../utils/dashboardWidgets'

/**
 * Loads a widget's data. Another query clears what is shown; a refresh
 * (another refreshKey) keeps it until the new data is there. A failure
 * replaces the data: an old number must not pass for the current one.
 */
export function useWidgetData<T>(widget: WidgetConfig, dashboardId: string, refreshKey = 0) {
  const query = JSON.stringify(shownQuery(widget))
  const owner = `${dashboardId} ${query}`
  const [state, setState] = useState<{ owner: string; data: T | null; error: string }>({ owner: '', data: null, error: '' })
  const sequence = useRef(0)

  useEffect(() => {
    const current = ++sequence.current
    const settle = (data: T | null, error: string) => {
      if (current === sequence.current) setState({ owner, data, error })
    }
    api
      .post<T>(`/dashboards/${dashboardId}/query?tz_offset_minutes=${-new Date().getTimezoneOffset()}`, JSON.parse(query))
      .then((data) => settle(data ?? null, ''), (err) => settle(null, err instanceof Error ? err.message : 'Failed to load'))
    return () => { sequence.current += 1 }
  }, [owner, dashboardId, query, refreshKey])

  const loading = state.owner !== owner
  return { loading, data: loading ? null : state.data, error: loading ? '' : state.error }
}
