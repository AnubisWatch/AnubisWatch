import { useWidgetData } from '../../hooks/useWidgetData'
import { formatMeasure, measureOf, periodLabel, shownQuery } from '../../utils/dashboardWidgets'
import { WidgetFrame, type WidgetProps } from './WidgetFrame'

export function StatWidget({ widget, dashboardId, refreshKey }: WidgetProps) {
  const { data, loading, error } = useWidgetData<Record<string, unknown>>(widget, dashboardId, refreshKey)
  const { metric, time_range } = shownQuery(widget)
  return (
    <WidgetFrame loading={loading} error={error} empty={false}>
      <div className="flex flex-col items-center justify-center h-full">
        <p className="text-3xl font-bold text-white whitespace-nowrap">{formatMeasure(metric, data?.[metric])}</p>
        {measureOf(widget)?.period && <p className="text-gray-500 text-xs mt-1">{periodLabel(time_range)}</p>}
      </div>
    </WidgetFrame>
  )
}
