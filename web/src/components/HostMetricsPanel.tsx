import { useEffect, useRef, useState } from 'react'
import { Cpu } from 'lucide-react'
import {
  CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis,
} from 'recharts'
import { formatDateTime, getDisplayTimeZone, useDisplayTimeZone } from '../utils/date'
import { api, type MetricsRange, type SoulMetrics } from '../api/client'

interface HostMetricsPanelProps {
  soulId: string
}

type Point = { t: number; avg: number; max: number }

const RANGES: MetricsRange[] = ['1h', '6h', '24h', '7d']
const MOUNT_COLORS = ['#10b981', '#38bdf8', '#f59e0b', '#a78bfa', '#f472b6', '#94a3b8']

const formatTick = (range: MetricsRange) => (t: number) => {
  const d = new Date(t * 1000)
  const timeZone = getDisplayTimeZone() || undefined
  return range === '7d'
    ? d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone })
    : d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', timeZone })
}

/** Rows keyed by bucket time, one column per named series. */
function merge(series: Record<string, Point[]>, field: 'avg' | 'max' = 'avg') {
  const rows = new Map<number, Record<string, number>>()
  for (const [name, points] of Object.entries(series)) {
    for (const p of points) {
      const row = rows.get(p.t) ?? { t: p.t }
      row[name] = p[field]
      rows.set(p.t, row)
    }
  }
  return [...rows.values()].sort((a, b) => a.t - b.t)
}

interface Line_ { key: string; label: string; color: string; dashed?: boolean }

function Chart({ title, unit, range, data, lines, max, headline }: {
  title: string
  unit: string
  range: MetricsRange
  data: Record<string, number>[]
  lines: Line_[]
  max?: number
  /** The number shown beside the title; defaults to the first line's latest value. */
  headline?: (latest: Record<string, number>) => number | undefined
}) {
  const last = data.length ? data[data.length - 1] : undefined
  const shown = last ? (headline ? headline(last) : last[lines[0]?.key]) : undefined
  return (
    <figure className="bg-gray-900/60 border border-gray-700/50 rounded-xl p-4" data-testid={`host-chart-${title.toLowerCase()}`}>
      <figcaption className="flex items-baseline justify-between mb-2">
        <span className="text-sm font-medium text-gray-300">{title}</span>
        <span className="text-sm text-white tabular-nums">
          {shown !== undefined ? `${shown.toFixed(1)}${unit}` : '—'}
        </span>
      </figcaption>
      {data.length === 0 ? (
        <div className="h-40 flex items-center justify-center text-gray-500 text-sm">No samples in this range</div>
      ) : (
        <div className="h-40">
          <ResponsiveContainer width="100%" height="100%">
            <LineChart data={data}>
              <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
              <XAxis dataKey="t" type="number" domain={['dataMin', 'dataMax']} stroke="#6b7280" fontSize={11}
                tickLine={false} tickFormatter={formatTick(range)} />
              <YAxis stroke="#6b7280" fontSize={11} tickLine={false} axisLine={false}
                domain={max ? [0, max] : [0, 'auto']} width={36} />
              <Tooltip
                labelFormatter={(t) => formatDateTime(Number(t) * 1000)}
                formatter={(v, name) => [`${Number(v).toFixed(1)}${unit}`, name]}
                contentStyle={{ backgroundColor: '#1f2937', border: '1px solid #374151', borderRadius: '8px', color: '#fff' }}
              />
              {lines.map((l) => (
                <Line key={l.key} type="monotone" dataKey={l.key} name={l.label} stroke={l.color}
                  strokeWidth={l.dashed ? 1 : 2} strokeDasharray={l.dashed ? '4 3' : undefined}
                  strokeOpacity={l.dashed ? 0.6 : 1} dot={false} isAnimationActive={false} connectNulls={false} />
              ))}
            </LineChart>
          </ResponsiveContainer>
        </div>
      )}
    </figure>
  )
}

export function HostMetricsPanel({ soulId }: HostMetricsPanelProps) {
  // Times follow Settings → Timezone; re-render when it changes.
  useDisplayTimeZone()
  const [range, setRange] = useState<MetricsRange>('24h')
  const [metrics, setMetrics] = useState<SoulMetrics | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const request = useRef(0)

  useEffect(() => {
    const seq = ++request.current
    const load = async () => {
      try {
        const result = await api.get<SoulMetrics>(`/souls/${soulId}/metrics?range=${range}`)
        if (seq !== request.current) return
        setMetrics(result)
        setError(null)
      } catch (err) {
        if (seq === request.current) setError(err instanceof Error ? err.message : 'Failed to load metrics')
      } finally {
        if (seq === request.current) setLoading(false)
      }
    }
    setLoading(true)
    setError(null)
    setMetrics(null) // Of another range or monitor.
    void load()
    const timer = window.setInterval(() => void load(), 30_000)
    return () => {
      request.current += 1
      window.clearInterval(timer)
    }
  }, [soulId, range])

  // CPU shows the average and, dashed, the peak of each bucket.
  const cpuRows = metrics
    ? merge({ avg: metrics.cpu }).map((row) => ({
        ...row,
        peak: metrics.cpu.find((p) => p.t === row.t)?.max ?? row.avg,
      }))
    : []
  const memoryRows = metrics ? merge({ memory: metrics.memory, swap: metrics.swap }) : []
  const loadRows = metrics ? merge({ load1: metrics.load1 }) : []
  const diskRows = metrics ? merge(Object.fromEntries(metrics.disks.map((d) => [d.mount, d.points]))) : []

  return (
    <section
      aria-labelledby="host-metrics-title"
      className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-6 space-y-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="host-metrics-title" className="text-lg font-semibold text-white flex items-center gap-2">
          <Cpu className="w-5 h-5 text-amber-300" />
          Host resources
        </h2>
        <div role="group" aria-label="Time range" className="flex gap-1">
          {RANGES.map((r) => (
            <button
              key={r}
              type="button"
              aria-pressed={range === r}
              onClick={() => setRange(r)}
              className={`px-3 py-1 rounded-lg text-xs transition-colors ${
                range === r ? 'bg-amber-600 text-white' : 'bg-gray-800 text-gray-400 hover:text-white'
              }`}
            >
              {r}
            </button>
          ))}
        </div>
      </div>

      {error && <p role="alert" className="text-sm text-rose-400">{error}</p>}

      {loading && <p role="status" className="text-sm text-gray-400">Loading…</p>}

      {!error && !loading && metrics?.samples === 0 && (
        <p className="text-sm text-gray-400" data-testid="host-metrics-empty">
          No samples in this range. Run <code className="text-amber-300">anubis agent</code> on the host with this
          soul's ping token (see the Heartbeat panel).
        </p>
      )}

      {metrics && metrics.samples > 0 && (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          <Chart title="CPU" unit="%" range={range} data={cpuRows} max={100} lines={[
            { key: 'avg', label: 'CPU avg', color: '#f59e0b' },
            { key: 'peak', label: 'CPU peak', color: '#f59e0b', dashed: true },
          ]} />
          <Chart title="Memory" unit="%" range={range} data={memoryRows} max={100} lines={[
            { key: 'memory', label: 'Memory', color: '#38bdf8' },
            { key: 'swap', label: 'Swap', color: '#a78bfa', dashed: true },
          ]} />
          <Chart title="Disk" unit="%" range={range} data={diskRows} max={100}
            headline={(row) => {
              const used = Object.entries(row).filter(([k]) => k !== 't').map(([, v]) => v)
              return used.length ? Math.max(...used) : undefined
            }}
            lines={metrics.disks.map((d, i) => ({ key: d.mount, label: d.mount, color: MOUNT_COLORS[i % MOUNT_COLORS.length] }))} />
          <Chart title="Load" unit="" range={range} data={loadRows} lines={[
            { key: 'load1', label: 'Load (1m)', color: '#f43f5e' },
          ]} />
        </div>
      )}
    </section>
  )
}
