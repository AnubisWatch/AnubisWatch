import { Bar, BarChart, CartesianGrid, Cell, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { useWidgetData } from '../../hooks/useWidgetData'
import { bucketLabel, chartTooltip } from '../../utils/dashboardWidgets'
import { WidgetFrame, type WidgetProps } from './WidgetFrame'

interface Point { time: string; count: number; passed: number; failed: number }

const statuses: Record<string, { name: string; color: string }> = {
  healthy: { name: 'Up', color: '#10b981' },
  unhealthy: { name: 'Down', color: '#f43f5e' },
  degraded: { name: 'Degraded', color: '#f59e0b' },
  embalmed: { name: 'Maintenance', color: '#8b5cf6' },
  unknown: { name: 'Not checked', color: '#6b7280' },
}

export function BarChartWidget({ widget, dashboardId, refreshKey }: WidgetProps) {
  const { data, loading, error } = useWidgetData<Point[] | Record<string, number>>(widget, dashboardId, refreshKey)
  const axis = { stroke: '#6b7280', fontSize: 12, tickLine: false }

  if (Array.isArray(data)) {
    return (
      <WidgetFrame loading={loading} error={error} empty={!data.some((point) => point.count > 0)}>
        <ResponsiveContainer width="100%" height="100%">
          <BarChart data={data}>
            <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
            <XAxis dataKey="time" {...axis} minTickGap={24} tickFormatter={(time: string) => bucketLabel(time, widget.query.time_range)} />
            <YAxis {...axis} axisLine={false} allowDecimals={false} width={48} />
            <Tooltip {...chartTooltip} cursor={{ fill: '#37415155' }} labelFormatter={(time) => bucketLabel(String(time), widget.query.time_range)} />
            <Bar dataKey="passed" name="Passed" stackId="checks" fill="#10b981" isAnimationActive={false} />
            <Bar dataKey="failed" name="Failed" stackId="checks" fill="#f43f5e" isAnimationActive={false} />
          </BarChart>
        </ResponsiveContainer>
      </WidgetFrame>
    )
  }

  // In the order of statuses; the server sends them sorted by name.
  const names = Object.keys(statuses)
  const place = (key: string) => (names.includes(key) ? names.indexOf(key) : names.length)
  const bars = Object.entries(data ?? {})
    .sort(([a], [b]) => place(a) - place(b))
    .filter((entry): entry is [string, number] => typeof entry[1] === 'number')
    .map(([key, value]) => ({ name: statuses[key]?.name ?? key, color: statuses[key]?.color ?? '#f59e0b', value }))
  return (
    <WidgetFrame loading={loading} error={error} empty={!bars.some((bar) => bar.value > 0)}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={bars}>
          <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
          <XAxis dataKey="name" {...axis} />
          <YAxis {...axis} axisLine={false} allowDecimals={false} width={48} />
          <Tooltip {...chartTooltip} cursor={{ fill: '#37415155' }} />
          <Bar dataKey="value" name="Monitors" isAnimationActive={false}>
            {bars.map((bar) => <Cell key={bar.name} fill={bar.color} />)}
          </Bar>
        </BarChart>
      </ResponsiveContainer>
    </WidgetFrame>
  )
}
