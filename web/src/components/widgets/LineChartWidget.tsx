import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { useWidgetData } from '../../hooks/useWidgetData'
import { bucketLabel, chartTooltip, formatMeasure } from '../../utils/dashboardWidgets'
import { WidgetFrame, type WidgetProps } from './WidgetFrame'

interface Point { time: string; count: number; avg_latency: number | null; uptime: number | null }

const series = {
  latency: { key: 'avg_latency', name: 'Response time' },
  uptime: { key: 'uptime', name: 'Uptime' },
  count: { key: 'count', name: 'Checks' },
} as const

export function LineChartWidget({ widget, dashboardId, refreshKey }: WidgetProps) {
  const { data, loading, error } = useWidgetData<Point[]>(widget, dashboardId, refreshKey)
  const { metric, time_range } = widget.query
  const { key, name } = series[metric as keyof typeof series] ?? series.count
  const points = Array.isArray(data) ? data : []

  return (
    <WidgetFrame loading={loading} error={error} empty={!points.some((point) => point.count > 0)}>
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={points}>
          <defs>
            <linearGradient id={`grad-${widget.id}`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="5%" stopColor="#f59e0b" stopOpacity={0.3} />
              <stop offset="95%" stopColor="#f59e0b" stopOpacity={0} />
            </linearGradient>
          </defs>
          <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
          <XAxis dataKey="time" stroke="#6b7280" fontSize={12} tickLine={false} minTickGap={24} tickFormatter={(time: string) => bucketLabel(time, time_range)} />
          <YAxis stroke="#6b7280" fontSize={12} tickLine={false} axisLine={false} width={64} domain={metric === 'uptime' ? [0, 100] : undefined} tickFormatter={(value: number) => formatMeasure(metric, value)} />
          <Tooltip {...chartTooltip} labelFormatter={(time) => bucketLabel(String(time), time_range)} formatter={(value) => [formatMeasure(metric, value), name]} />
          {/* A period of one bucket is a point, which only a dot shows. */}
          <Area type="monotone" dataKey={key} stroke="#f59e0b" strokeWidth={2} fill={`url(#grad-${widget.id})`} dot={points.filter((p) => p.count > 0).length < 2} isAnimationActive={false} />
        </AreaChart>
      </ResponsiveContainer>
    </WidgetFrame>
  )
}
