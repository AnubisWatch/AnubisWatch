import type { ReactNode } from 'react'
import type { WidgetConfig } from '../../api/client'

export interface WidgetProps {
  widget: WidgetConfig
  dashboardId: string
  /** Another value loads the data again. */
  refreshKey?: number
}

/** What a widget shows while it has no data to draw. */
export function WidgetFrame({ loading, error, empty, children }: { loading: boolean; error: string; empty: boolean; children: ReactNode }) {
  if (loading) {
    return (
      <div className="flex items-center justify-center h-full" role="status" aria-label="Loading widget">
        <div className="w-6 h-6 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
      </div>
    )
  }
  if (error) {
    return (
      <div role="alert" className="flex flex-col items-center justify-center h-full text-center px-4">
        <p className="text-rose-400 text-sm mb-1">Could not load</p>
        <p className="text-gray-400 text-xs break-words max-w-full">{error}</p>
      </div>
    )
  }
  if (empty) {
    return <div className="flex items-center justify-center h-full text-gray-500 text-sm">No data in this period</div>
  }
  return <>{children}</>
}
