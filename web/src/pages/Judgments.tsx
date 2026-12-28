import { useState } from 'react'
import {
  Filter,
  CheckCircle2,
  XCircle,
  Clock,
  Search,
  ChevronDown,
  Calendar,
  Activity,
  Server,
  Globe,
  Download,
  RefreshCw
} from 'lucide-react'
import { Link } from 'react-router-dom'
import { useJudgments } from '../api/hooks'
import { Judgment } from '../api/client'
import { useSafeTimeout } from '../hooks/useSafeTimeout'
import { formatDateTime, useDisplayTimeZone } from '../utils/date'
import { PageHeader } from '../components/PageHeader'

/** Rows shown at first; there can be 500. */
const PAGE_SIZE = 50

// Nearest-rank percentile of latencies in milliseconds; 0 for no samples.
function percentile(values: number[], p: number): number {
  const sorted = values.filter(Number.isFinite).sort((a, b) => a - b)
  if (sorted.length === 0) return 0
  const rank = Math.max(1, Math.ceil((p / 100) * sorted.length))
  return Math.round(sorted[rank - 1])
}

export function Judgments() {
  // Dates follow Settings → Timezone; re-render when it changes.
  useDisplayTimeZone()
  const later = useSafeTimeout()
  const { data: judgmentsData, loading, error, refetch } = useJudgments()
  const [filter, setFilter] = useState('all')
  const [search, setSearch] = useState('')
  const [timeRange, setTimeRange] = useState('24h')
  const [refreshing, setRefreshing] = useState(false)
  const [visible, setVisible] = useState(PAGE_SIZE)

  const judgments: Judgment[] = judgmentsData || []
  // Live refreshes load too: only without any data is the result unknown.
  const unknown = judgments.length === 0 && (loading || Boolean(error))

  const handleRefresh = async () => {
    setRefreshing(true)
    await Promise.allSettled([refetch()])
    later(() => setRefreshing(false), 500)
  }

  const timeRangeCutoff = () => {
    const now = Date.now()
    switch (timeRange) {
      case '1h': return now - 60 * 60 * 1000
      case '24h':
      default:
        return now - 24 * 60 * 60 * 1000
    }
  }

  const cutoff = timeRangeCutoff()
  const inPeriod = judgments.filter(j => {
    const timestamp = new Date(j.timestamp).getTime()
    return Number.isFinite(timestamp) && timestamp >= cutoff
  })
  const query = search.toLowerCase()
  const filteredJudgments = inPeriod.filter(j => {
    const matchesFilter = filter === 'all' || j.status === filter
    return matchesFilter && [j.soul_name || j.soul_id, j.region || ''].some(text => text.toLowerCase().includes(query))
  })

  // Only installs with probe regions have anything to put in the column.
  const showRegion = judgments.some(j => j.region)

  const csvCell = (value: unknown) => {
    const text = value === undefined || value === null ? '' : String(value)
    return `"${text.replace(/"/g, '""')}"`
  }

  const handleExport = () => {
    const header = ['id', 'soul_id', 'soul_name', 'status', 'latency_ms', 'status_code', 'region', 'timestamp', 'error']
    const rows = filteredJudgments.map(j => [
      j.id,
      j.soul_id,
      j.soul_name || '',
      j.status,
      j.latency,
      j.status_code ?? '',
      j.region || '',
      j.timestamp,
      j.error || '',
    ])
    const csv = [
      header.map(csvCell).join(','),
      ...rows.map(row => row.map(csvCell).join(',')),
    ].join('\n')
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `anubis-judgments-${timeRange}.csv`
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
  }

  const total = inPeriod.length
  const passed = inPeriod.filter(j => j.status === 'passed').length
  const stats = {
    total,
    passed,
    failed: inPeriod.filter(j => j.status === 'failed').length,
    avgLatency: Math.round(inPeriod.reduce((acc, j) => acc + j.latency, 0) / total),
    p95Latency: percentile(inPeriod.map(j => j.latency), 95),
    // Rounded down: 100% means that nothing failed.
    successRate: Math.floor((passed / total) * 1000) / 10
  }

  // HTTP-style codes: 2xx/3xx green, 4xx amber, 5xx red. Other protocols'
  // codes (DNS rcode, ...) are shown neutral.
  const getStatusCodeColor = (code: number) => {
    if (code >= 200 && code < 400) return 'text-emerald-400'
    if (code >= 400 && code < 500) return 'text-amber-400'
    if (code >= 500 && code < 600) return 'text-rose-400'
    return 'text-gray-300'
  }

  return (
    <div className="space-y-8">
      {/* Header */}
      <PageHeader title="Checks" lore="Weighings" description="The latest check results from the last 24 hours: up to 100 per monitor and 500 in total.">
          <button
            onClick={handleRefresh}
            className={`p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all ${refreshing ? 'animate-spin' : ''}`}
            aria-label="Refresh checks"
          >
            <RefreshCw className="w-5 h-5" />
          </button>
          <button
            onClick={handleExport}
            disabled={filteredJudgments.length === 0}
            className="flex items-center gap-2 px-4 py-2.5 bg-gray-800 hover:bg-gray-700 disabled:opacity-50 disabled:cursor-not-allowed text-white rounded-xl transition-all font-medium"
          >
            <Download className="w-4 h-4" />
            Export
          </button>
      </PageHeader>

      {/* Stats Grid */}
      <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-4">
        {[
          { label: 'Checks', value: stats.total, color: 'text-white' },
          { label: 'Passed', value: stats.passed, color: 'text-emerald-400' },
          { label: 'Failed', value: stats.failed, color: !unknown && stats.failed > 0 ? 'text-rose-400' : 'text-white' },
          { label: 'Success Rate', value: stats.total > 0 ? `${stats.successRate}%` : '—', color: 'text-white' },
          { label: 'Avg Latency', value: stats.total > 0 ? `${stats.avgLatency}ms` : '—', color: 'text-white' },
          { label: 'P95 Latency', value: stats.total > 0 ? `${stats.p95Latency}ms` : '—', color: 'text-white' },
        ].map((card) => (
          <div key={card.label} className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-4">
            <p className="text-gray-400 text-sm font-medium">{card.label}</p>
            <p className={`text-2xl font-bold mt-1 ${card.color}`}>{unknown ? '—' : card.value}</p>
          </div>
        ))}
      </div>

      {/* Filters */}
      <div className="flex flex-col lg:flex-row items-stretch lg:items-center gap-4">
        <div className="relative flex-1 max-w-md">
          <Search className="absolute left-4 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
          <input
            type="text"
            aria-label="Search checks"
            placeholder="Search by monitor or region..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="w-full bg-gray-900 border border-gray-700/50 rounded-xl pl-11 pr-4 py-3 text-sm text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50 transition-colors"
          />
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <div className="relative">
            <Filter className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
            <select
              aria-label="Status"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              className="bg-gray-900 border border-gray-700/50 rounded-xl pl-10 pr-8 py-3 text-sm text-white focus:outline-none focus:border-amber-500/50 appearance-none cursor-pointer"
            >
              <option value="all">All Checks</option>
              <option value="passed">Passed Only</option>
              <option value="failed">Failed Only</option>
              <option value="degraded">Degraded Only</option>
              <option value="maintenance">Maintenance Only</option>
            </select>
            <ChevronDown className="absolute right-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500 pointer-events-none" />
          </div>

          <div className="relative">
            <Calendar className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
            <select
              aria-label="Period"
              value={timeRange}
              onChange={(e) => setTimeRange(e.target.value)}
              className="bg-gray-900 border border-gray-700/50 rounded-xl pl-10 pr-8 py-3 text-sm text-white focus:outline-none focus:border-amber-500/50 appearance-none cursor-pointer"
            >
              <option value="1h">Last Hour</option>
              <option value="24h">Last 24 Hours</option>
            </select>
            <ChevronDown className="absolute right-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500 pointer-events-none" />
          </div>
        </div>
      </div>

      {error && judgments.length > 0 && (
        <p role="alert" className="p-4 bg-rose-500/10 border border-rose-500/30 rounded-xl text-sm text-rose-300">
          Could not refresh, so this may be out of date: {error}
        </p>
      )}

      {/* Content */}
      {loading && judgments.length === 0 ? (
        <div className="flex items-center justify-center py-16">
          <div className="w-8 h-8 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
        </div>
      ) : error && judgments.length === 0 ? (
        <div className="text-center py-16">
          <XCircle className="w-12 h-12 text-rose-500 mx-auto mb-4" />
          <p className="text-gray-400">{error}</p>
          <button
            onClick={handleRefresh}
            className="mt-4 px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg transition-colors"
          >
            Try Again
          </button>
        </div>
      ) : filteredJudgments.length === 0 ? (
        <div className="text-center py-16">
          <Activity className="w-12 h-12 text-gray-600 mx-auto mb-4" />
          <h3 className="text-lg font-semibold text-white mb-2">{judgments.length > 0 ? 'No checks match your filters' : 'No checks yet'}</h3>
          <p className="text-gray-400 mb-4">{judgments.length > 0 ? 'Try another monitor name, status or period' : 'Results appear here as monitors are checked'}</p>
          <Link
            to="/souls"
            className="inline-flex items-center gap-2 px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg transition-colors"
          >
            Go to Monitors
          </Link>
        </div>
      ) : (
        <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl overflow-x-auto">
          <table className="w-full">
            <thead className="bg-gray-800/50">
              <tr>
                <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Status</th>
                <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Monitor</th>
                <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Latency</th>
                <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Code</th>
                {showRegion && <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Region</th>}
                <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Time</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-700/50">
              {filteredJudgments.slice(0, visible).map((judgment) => (
                  <tr key={judgment.id} className="hover:bg-gray-800/30 transition-colors group">
                    <td className="px-6 py-4">
                      <div className={`inline-flex items-center gap-2 px-3 py-1.5 rounded-lg text-sm font-semibold ${
                        judgment.status === 'passed'
                          ? 'bg-emerald-500/10 text-emerald-400'
                          : judgment.status === 'degraded' || judgment.status === 'pending'
                            ? 'bg-amber-500/10 text-amber-400'
                            : judgment.status === 'maintenance'
                              ? 'bg-sky-500/10 text-sky-400'
                              : 'bg-rose-500/10 text-rose-400'
                      }`}>
                        {judgment.status === 'passed' ? (
                          <CheckCircle2 className="w-4 h-4" />
                        ) : judgment.status !== 'failed' ? (
                          <Activity className="w-4 h-4" />
                        ) : (
                          <XCircle className="w-4 h-4" />
                        )}
                        <span className="capitalize">{judgment.status}</span>
                      </div>
                    </td>
                    <td className="px-6 py-4">
                      <div>
                        <Link to={`/souls/${judgment.soul_id}`} className="font-semibold text-white hover:text-amber-400 transition-colors flex items-center gap-2 whitespace-nowrap">
                          <Server className="w-4 h-4 text-gray-500" />
                          {judgment.soul_name || judgment.soul_id}
                        </Link>
                        {judgment.error && (
                          <p className={`text-sm mt-1 ${judgment.status === 'failed' ? 'text-rose-400' : 'text-gray-500'}`}>
                            {judgment.error}
                          </p>
                        )}
                      </div>
                    </td>
                    <td className="px-6 py-4">
                      <div className="flex items-center gap-2">
                        <Clock className="w-4 h-4 text-gray-500" />
                        <span className={`font-mono font-medium ${
                          judgment.latency > 1000 ? 'text-amber-400' : 'text-emerald-400'
                        }`}>
                          {judgment.latency}ms
                        </span>
                      </div>
                    </td>
                    <td className="px-6 py-4">
                      {judgment.status_code ? (
                        <span className={`font-mono text-sm font-semibold ${getStatusCodeColor(judgment.status_code)}`}>
                          {judgment.status_code}
                        </span>
                      ) : (
                        <span className="text-sm text-gray-500" title="Not applicable to this check type">—</span>
                      )}
                    </td>
                    {showRegion && <td className="px-6 py-4">
                      <div className="flex items-center gap-2 text-gray-400">
                        <Globe className="w-4 h-4" />
                        <span className="text-sm">{judgment.region || '—'}</span>
                      </div>
                    </td>}
                    <td className="px-6 py-4">
                      <span className="text-sm text-gray-400">
                        {formatDateTime(judgment.timestamp)}
                      </span>
                    </td>
                  </tr>
              ))}
            </tbody>
          </table>
          {filteredJudgments.length > visible && (
            <div className="p-4 text-center border-t border-gray-700/50">
              <button
                onClick={() => setVisible(visible + PAGE_SIZE)}
                className="px-4 py-2 bg-gray-800 hover:bg-gray-700 text-white rounded-lg transition-colors text-sm"
              >
                Show more ({visible} of {filteredJudgments.length})
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
