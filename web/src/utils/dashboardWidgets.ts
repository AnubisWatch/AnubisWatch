import type { WidgetConfig, WidgetQuery } from '../api/client'
import { formatDate, formatTime } from './date'

type WidgetType = WidgetConfig['type']
type Query = Pick<WidgetQuery, 'source' | 'metric'>

/** Something a widget can show, and the displays that can show it. */
export interface Measure {
  value: string
  label: string
  /** The query behind each display that suits the measure, best first. */
  displays: Partial<Record<WidgetType, Query>>
  /** Measured over a period, else as of now. */
  period: boolean
  /** Can be limited to one monitor. */
  perMonitor: boolean
}

export const measures: Measure[] = [
  {
    value: 'uptime', label: 'Uptime', period: true, perMonitor: true,
    displays: { gauge: { source: 'stats', metric: 'uptime' }, stat: { source: 'stats', metric: 'uptime' }, line_chart: { source: 'judgments', metric: 'uptime' } },
  },
  {
    value: 'latency', label: 'Response time', period: true, perMonitor: true,
    displays: { line_chart: { source: 'judgments', metric: 'latency' }, stat: { source: 'stats', metric: 'latency' } },
  },
  {
    value: 'checks', label: 'Passed and failed checks', period: true, perMonitor: true,
    displays: { bar_chart: { source: 'judgments', metric: 'count' } },
  },
  {
    value: 'failures', label: 'Number of failed checks', period: true, perMonitor: true,
    displays: { stat: { source: 'stats', metric: 'failures' } },
  },
  {
    value: 'status', label: 'Monitors by status', period: false, perMonitor: false,
    displays: { bar_chart: { source: 'souls', metric: 'status_distribution' } },
  },
  {
    value: 'list', label: 'List of monitors', period: false, perMonitor: false,
    displays: { table: { source: 'souls', metric: 'list' } },
  },
  {
    value: 'down', label: 'Monitors down', period: false, perMonitor: false,
    displays: { stat: { source: 'stats', metric: 'dead' } },
  },
  {
    value: 'monitors', label: 'Number of monitors', period: false, perMonitor: false,
    displays: { stat: { source: 'souls', metric: 'count' } },
  },
  {
    value: 'incidents', label: 'Open incidents', period: false, perMonitor: false,
    displays: { stat: { source: 'alerts', metric: 'count' } },
  },
]

export const displayLabels: Record<WidgetType, string> = {
  stat: 'Number',
  gauge: 'Gauge',
  line_chart: 'Line chart',
  bar_chart: 'Bar chart',
  table: 'Table',
}

export const periods = [
  { value: '1h', label: 'Last hour' },
  { value: '24h', label: 'Last 24 hours' },
  { value: '7d', label: 'Last 7 days' },
  { value: '30d', label: 'Last 30 days' },
  { value: '90d', label: 'Last 90 days' },
]

export const sizes = [
  { value: 'small', label: 'Small', width: 3, height: 2 },
  { value: 'medium', label: 'Medium', width: 6, height: 3 },
  { value: 'large', label: 'Full width', width: 12, height: 4 },
]

/** The measure a stored widget shows, or undefined for one made elsewhere. */
export function measureOf(widget: Pick<WidgetConfig, 'type' | 'query'>): Measure | undefined {
  const query = shownQuery(widget)
  return measures.find((measure) => {
    const own = measure.displays[widget.type]
    return own?.source === query.source && own.metric === query.metric
  })
}

/**
 * The query that answers what the widget shows. A number of a time series was
 * accepted by the old form but is no number, so ask for the period's total.
 */
export function shownQuery(widget: Pick<WidgetConfig, 'type' | 'query'>): WidgetQuery & { metric: string; time_range: string } {
  const { query, type } = widget
  if (type !== 'stat' && type !== 'gauge') return query
  if (query.source !== 'judgments') return query
  return { ...query, source: 'stats', metric: query.metric === 'count' ? 'checks' : query.metric }
}

export function periodLabel(range: string): string {
  return periods.find((period) => period.value === range)?.label ?? `Last ${range}`
}

/** A measured number with its unit; a missing one is a dash. */
export function formatMeasure(metric: string, value: unknown): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '—'
  if (metric === 'uptime') return `${value.toLocaleString(undefined, { maximumFractionDigits: 2 })}%`
  if (metric === 'latency') return `${value.toLocaleString(undefined, { maximumFractionDigits: 1 })} ms`
  return value.toLocaleString()
}

/** Axis label of a bucket: the time for periods up to two days, else the date. */
export function bucketLabel(time: string, range: string): string {
  const hourly = /^\d+h$/.test(range) && parseInt(range, 10) <= 48
  return hourly ? formatTime(time).replace(/^(\d+:\d+):\d+/, '$1') : formatDate(time)
}

export const chartTooltip = {
  contentStyle: { backgroundColor: '#1f2937', border: '1px solid #374151', borderRadius: '8px', color: '#fff' },
}
