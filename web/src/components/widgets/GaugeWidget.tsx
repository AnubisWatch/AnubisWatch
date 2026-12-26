import { useWidgetData } from '../../hooks/useWidgetData'
import { formatMeasure, periodLabel, shownQuery } from '../../utils/dashboardWidgets'
import { StatWidget } from './StatWidget'
import { WidgetFrame, type WidgetProps } from './WidgetFrame'

/** Only a percentage has a full scale; any other measure shows as a number. */
export function GaugeWidget(props: WidgetProps) {
  return shownQuery(props.widget).metric === 'uptime' ? <UptimeGauge {...props} /> : <StatWidget {...props} />
}

function UptimeGauge({ widget, dashboardId, refreshKey }: WidgetProps) {
  const { data, loading, error } = useWidgetData<{ uptime?: number | null }>(widget, dashboardId, refreshKey)
  const value = data?.uptime
  const known = typeof value === 'number'
  const percent = known ? Math.min(100, Math.max(0, value)) : 0
  const threshold = widget.thresholds?.find((t) => (t.op === 'lt' ? percent < t.value : percent > t.value))
  const color = threshold?.color ?? (percent >= 99 ? '#10b981' : percent >= 95 ? '#f59e0b' : '#f43f5e')
  const text = formatMeasure('uptime', value)

  return (
    <WidgetFrame loading={loading} error={error} empty={!known}>
      <div className="flex flex-col items-center justify-center h-full">
        <svg viewBox="0 0 120 70" className="flex-1 min-h-0 w-full" role="img" aria-label={`${widget.title}: ${text}`}>
          <path d="M 10 60 A 50 50 0 0 1 110 60" fill="none" stroke="#374151" strokeWidth="10" strokeLinecap="round" pathLength={100} />
          {percent > 0 && (
            <path d="M 10 60 A 50 50 0 0 1 110 60" fill="none" stroke={color} strokeWidth="10" strokeLinecap="round" pathLength={100} strokeDasharray={`${percent} 100`} />
          )}
          <text x="60" y="58" textAnchor="middle" fontSize="18" fontWeight="700" fill="currentColor" className="text-white">{text}</text>
        </svg>
        <p className="text-gray-500 text-xs mt-1">{periodLabel(shownQuery(widget).time_range)}</p>
      </div>
    </WidgetFrame>
  )
}
