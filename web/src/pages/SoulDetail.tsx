import { ConfigFileBadge } from '../components/ConfigFileBadge'
import { useParams, useNavigate } from 'react-router-dom'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { HeartbeatPanel } from '../components/HeartbeatPanel'
import { HostMetricsPanel } from '../components/HostMetricsPanel'
import { LocationsPanel } from '../components/LocationsPanel'
import { FlappingBadge } from '../components/SoulReliabilityFields'
import {
  ArrowLeft,
  Activity,
  Clock,
  Globe,
  CheckCircle2,
  XCircle,
  RefreshCw,
  Zap,
  TrendingUp,
  Calendar,
  Server,
  Settings2,
  Tag,
  Timer,
  MapPin,
  Play,
  Pause,
  Edit3,
  Trash2,
  Copy,
  ChevronRight,
  AlertTriangle,
  Loader2
} from 'lucide-react'
import { useState, useMemo, useEffect, useRef } from 'react'
import { useSoul, useSoulJudgments, useSoulUptime } from '../api/hooks'
import type { Judgment, UptimeRange } from '../api/client'
import { useRealtimeRefresh } from '../hooks/useRealtimeRefresh'
import type { LucideIcon } from 'lucide-react'
import { useCan } from '../utils/permissions'
import { formatDate, formatInterval, formatTime, useDisplayTimeZone, zonedParts } from '../utils/date'
import { getStatusColor, getStatusLabel, getStatusText } from '../utils/statusUtils'

interface UptimeData {
  key: string
  /** Axis label; empty for buckets between labelled ones */
  label: string
  checks: number
  /** null when the day had no checks */
  uptime: number | null
  responseTime: number
}

const TABS = ['overview', 'performance', 'history', 'settings'] as const
type TabId = (typeof TABS)[number]

export function SoulDetail() {
  // Dates follow Settings → Timezone; re-render when it changes.
  useDisplayTimeZone()
  const can = useCan()
  const { id } = useParams()
  const navigate = useNavigate()
  const [timeRange, setTimeRange] = useState<UptimeRange>('24h')
  const [activeTab, setActiveTab] = useState<TabId>('overview')
  const [isDeleting, setIsDeleting] = useState(false)
  const [isChecking, setIsChecking] = useState(false)
  const [checkResult, setCheckResult] = useState<{ success: boolean; warning?: boolean; message: string } | null>(null)
  const checkSequence = useRef(0)

  useEffect(() => {
    checkSequence.current += 1
    setIsChecking(false)
    setCheckResult(null)
    return () => { checkSequence.current += 1 }
  }, [id])

  const { soul: loadedSoul, loading: soulLoading, error: soulError, refetch, updateSoul, deleteSoul, forceCheck } = useSoul(id)
  const {
    data: judgmentsData,
    loading: judgmentsLoading,
    error: judgmentsError,
    refetch: refetchJudgments,
  } = useSoulJudgments(id)

  // A refresh keeps the page in view; another monitor's data never shows here.
  const soul = loadedSoul?.id === id ? loadedSoul : null
  const judgments = useMemo(
    () => (judgmentsData ?? []).filter((j) => !j.soul_id || j.soul_id === id),
    [judgmentsData, id]
  )

  // Uptime comes from the server's 24h/7d/30d summary. The judgments list
  // only holds the latest results of the last day, so figures derived from it
  // could not cover 7 or 30 days. A period without checks is null, not 100%.
  const { data: uptime, refetch: refetchUptime } = useSoulUptime(id, timeRange)

  useRealtimeRefresh(
    ['soul_update', 'judgment', 'status'],
    () => Promise.all([refetch(), refetchJudgments(), refetchUptime()]),
    750,
    (message) => {
      const event = message.data as { id?: string; soul_id?: string } | undefined
      const about = message.type === 'soul_update' ? event?.id : event?.soul_id
      return !about || about === id
    }
  )

  const stats = useMemo(() => {
    const w24 = uptime?.windows?.['24h']
    const w30 = uptime?.windows?.['30d']
    return {
      uptime24h: w24?.uptime_percent ?? null,
      uptime7d: uptime?.windows?.['7d']?.uptime_percent ?? null,
      uptime30d: w30?.uptime_percent ?? null,
      // Only failed checks: there is no response to time.
      avgResponse: w24 && w24.checks > w24.failures ? Math.round(w24.avg_latency_ms) : null,
      totalChecks: w30?.checks ?? 0,
      failures: w30?.failures ?? 0,
    }
  }, [uptime])

  // The selected range, bucketed by the server in the display time zone.
  const uptimeData: UptimeData[] = useMemo(() => {
    const points = Array.isArray(uptime?.series?.points) ? uptime.series.points : []
    // Label at most about eight buckets so 24 or 30 bars stay readable.
    const every = Math.max(1, Math.ceil(points.length / 8))
    return points.map((point, i) => ({
      key: point.start,
      label: i % every === 0 ? bucketLabel(point.start, timeRange) : '',
      checks: point.checks,
      uptime: point.uptime_percent === null ? null : Math.round(point.uptime_percent * 10) / 10,
      responseTime: Math.round(point.avg_latency_ms / 10), // Scale for display
    }))
  }, [uptime, timeRange])

  const handleToggleEnabled = async () => {
    if (!soul) return
    const sequence = checkSequence.current
    try {
      await updateSoul({ enabled: !soul.enabled })
    } catch (err) {
      if (sequence !== checkSequence.current) return
      setCheckResult({
        success: false,
        message: `Could not ${soul.enabled ? 'pause' : 'resume'}: ${err instanceof Error ? err.message : 'Unknown error'}`,
      })
    }
  }

  const [showDeleteDialog, setShowDeleteDialog] = useState(false)

  const handleDelete = async () => {
   setShowDeleteDialog(true)
  }

  const handleConfirmDelete = async () => {
   if (!soul) return
   setShowDeleteDialog(false)
   setIsDeleting(true)
   try {
   await deleteSoul()
   navigate('/souls')
   } catch (err) {
   alert('Failed to delete monitor: ' + (err instanceof Error ? err.message : 'Unknown error'))
   } finally {
   setIsDeleting(false)
   }
  }

  const handleForceCheck = async () => {
    if (!soul) return
    const sequence = ++checkSequence.current
    setIsChecking(true)
    setCheckResult(null)
    try {
      const result = await forceCheck()
      if (sequence !== checkSequence.current) return
      // Neither degraded nor maintenance nor a pending result is a failure.
      const other = { degraded: 'Degraded', maintenance: 'In maintenance', pending: 'No result yet' }[String(result?.status)]
      setCheckResult({
        success: result?.status === 'passed',
        warning: Boolean(other),
        message: result?.status === 'passed'
          ? `Check passed! Latency: ${result.latency}ms`
          : other
            ? other + (result?.error ? `: ${result.error}` : '')
            : `Check failed: ${result?.error || 'Unknown error'}`
      })
      await Promise.all([refetch(), refetchJudgments(), refetchUptime()])
    } catch (err) {
      if (sequence === checkSequence.current) {
        setCheckResult({
          success: false,
          message: 'Check failed: ' + (err instanceof Error ? err.message : 'Unknown error')
        })
      }
    } finally {
      if (sequence === checkSequence.current) {
        setIsChecking(false)
        setTimeout(() => {
          if (sequence === checkSequence.current) setCheckResult(null)
        }, 5000)
      }
    }
  }

  const handleCopyTarget = () => {
    if (soul?.target) {
      navigator.clipboard.writeText(soul.target)
    }
  }

  const getStatusIcon = (status: string) => {
    switch (status) {
      case 'passed': return <CheckCircle2 className="w-5 h-5 text-emerald-400" />
      case 'failed': return <XCircle className="w-5 h-5 text-rose-400" />
      case 'pending': return <Activity className="w-5 h-5 text-amber-400" />
      case 'degraded': return <Activity className="w-5 h-5 text-amber-400" />
      case 'maintenance': return <Activity className="w-5 h-5 text-sky-400" />
      default: return <Activity className="w-5 h-5 text-gray-400" />
    }
  }

  const getStatusTextColor = (status: string) => {
    switch (status) {
      case 'passed': return 'text-emerald-400'
      case 'failed': return 'text-rose-400'
      case 'pending': return 'text-amber-400'
      case 'degraded': return 'text-amber-400'
      case 'maintenance': return 'text-sky-400'
      default: return 'text-gray-400'
    }
  }

  if (soulLoading && !soul) {
    return (
      <div className="flex items-center justify-center py-32">
        <div className="w-10 h-10 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
      </div>
    )
  }

  if (!soul) {
    return (
      <div className="text-center py-16">
        <AlertTriangle className="w-12 h-12 text-rose-500 mx-auto mb-4" />
        <p className="text-gray-400">{soulError || 'Monitor not found'}</p>
        <button
          onClick={() => navigate('/souls')}
          className="mt-4 px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg transition-colors"
        >
          Back to Monitors
        </button>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      {/* Breadcrumb */}
      <div className="flex items-center gap-2 text-sm text-gray-500">
        <button
          onClick={() => navigate('/souls')}
          className="hover:text-amber-400 transition-colors"
        >
          Monitors
        </button>
        <ChevronRight className="w-4 h-4" />
        <span className="text-gray-300">{soul.name}</span>
      </div>

      {soulError && (
        <p role="alert" className="p-4 bg-rose-500/10 border border-rose-500/30 rounded-xl text-sm text-rose-300">
          Could not refresh, so this may be out of date: {soulError}
        </p>
      )}

      {/* Header */}
      <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
        <div className="flex min-w-0 items-center gap-4">
          <button
            onClick={() => navigate('/souls')}
            className="p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all"
            aria-label="Back to monitors"
          >
            <ArrowLeft className="w-5 h-5" />
          </button>
          <div className="min-w-0 [overflow-wrap:anywhere]">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <h1 className="text-2xl sm:text-3xl font-bold text-white">{soul.name}</h1>
              <ConfigFileBadge id={soul.id} changes="fixed" className="" />
              <span className={`inline-flex items-center gap-2 px-2.5 py-1 rounded-lg text-xs font-semibold bg-gray-800 ${
                soul.enabled ? getStatusText(soul.status) : 'text-gray-500'
              }`}>
                <span className={`w-2 h-2 rounded-full ${soul.enabled ? getStatusColor(soul.status) : 'bg-gray-500'}`} />
                {soul.enabled ? getStatusLabel(soul.status) : 'Paused'}
              </span>
              <FlappingBadge flapping={soul.flapping} />
            </div>
            {soul.type === 'heartbeat' ? (
            <p className="text-gray-400 flex items-center gap-2 mt-1">
              <Activity className="w-4 h-4 text-rose-300" />
              <span>Heartbeat (push) monitor</span>
            </p>
            ) : (
            <p className="text-gray-400 flex items-center gap-2 mt-1">
              <Globe className="w-4 h-4 shrink-0 text-amber-400" />
              <span className="min-w-0 font-mono">{soul.target}</span>
              <button
                onClick={handleCopyTarget}
                className="p-1 hover:bg-gray-800 rounded transition-colors"
                aria-label="Copy target"
                title="Copy target"
              >
                <Copy className="w-3 h-3" />
              </button>
            </p>
            )}
          </div>
        </div>

        <div className="flex items-center gap-2 flex-wrap">
          {checkResult && (
            <span role="status" className={`text-sm px-3 py-1.5 rounded-lg ${
              checkResult.success ? 'bg-emerald-500/10 text-emerald-400' : checkResult.warning ? 'bg-amber-500/10 text-amber-400' : 'bg-rose-500/10 text-rose-400'
            }`}>
              {checkResult.message}
            </span>
          )}
          <button
            onClick={handleToggleEnabled}
            hidden={!can('souls:write')}
            className="flex items-center gap-2 px-4 py-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all"
          >
            {soul.enabled ? <Pause className="w-4 h-4" /> : <Play className="w-4 h-4" />}
            {soul.enabled ? 'Pause' : 'Resume'}
          </button>
          <button
            onClick={() => navigate(`/souls/${id}/edit`)}
            hidden={!can('souls:write')}
            className="flex items-center gap-2 px-4 py-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all"
          >
            <Edit3 className="w-4 h-4" />
            Edit
          </button>
          <button
            onClick={handleForceCheck}
            hidden={!can('souls:write') || soul.type === 'heartbeat'}
            disabled={isChecking}
            className="flex items-center gap-2 px-4 py-2.5 bg-amber-600 hover:bg-amber-500 disabled:opacity-50 text-white rounded-xl transition-all shadow-lg shadow-amber-600/20"
          >
            {isChecking ? <Loader2 className="w-4 h-4 animate-spin" /> : <RefreshCw className="w-4 h-4" />}
            Check Now
          </button>
          <button
            onClick={handleDelete}
            hidden={!can('souls:write')}
            disabled={isDeleting}
            className="p-2.5 bg-rose-500/10 hover:bg-rose-500/20 text-rose-400 rounded-xl transition-all disabled:opacity-50"
            aria-label="Delete monitor"
          >
            {isDeleting ? <Loader2 className="w-5 h-5 animate-spin" /> : <Trash2 className="w-5 h-5" />}
          </button>
        </div>
      </div>

      {soul.type !== 'heartbeat' && <LocationsPanel soulId={soul.id} />}
      {soul.type === 'heartbeat' && soul.agent && <HostMetricsPanel soulId={soul.id} />}
      {soul.type === 'heartbeat' && <HeartbeatPanel soulId={soul.id} canManage={can('souls:write')} />}

      {/* Stats Grid */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <StatCard
          label="Uptime (24h)"
          value={stats.uptime24h === null ? '—' : `${stats.uptime24h}%`}
          subValue={stats.uptime24h === null ? 'No checks yet' : stats.uptime24h >= 99.9 ? 'Excellent' : stats.uptime24h >= 99 ? 'Good' : 'Needs Attention'}
          icon={Activity}
          {...uptimeCardColors(stats.uptime24h)}
        />
        <StatCard
          label="Avg Response"
          value={stats.avgResponse === null ? '—' : `${stats.avgResponse}ms`}
          subValue={stats.avgResponse === null ? 'No successful checks' : stats.avgResponse < 100 ? 'Fast' : stats.avgResponse < 500 ? 'Normal' : 'Slow'}
          icon={Zap}
          gradient="from-amber-500/20 to-amber-600/10"
          iconColor="text-amber-400"
          borderColor="border-amber-500/20"
        />
        <StatCard
          label="Total Checks"
          value={stats.totalChecks.toLocaleString()}
          subValue="Last 30 days"
          icon={CheckCircle2}
          gradient="from-blue-500/20 to-blue-600/10"
          iconColor="text-blue-400"
          borderColor="border-blue-500/20"
        />
        <StatCard
          label="Failures"
          value={stats.failures.toString()}
          subValue={stats.totalChecks > 0 ? `${((stats.failures / stats.totalChecks) * 100).toFixed(2)}% rate` : 'No checks yet'}
          icon={XCircle}
          gradient="from-rose-500/20 to-rose-600/10"
          iconColor="text-rose-400"
          borderColor="border-rose-500/20"
        />
      </div>

      {/* Tabs */}
      <div className="border-b border-gray-700/50">
        <nav className="flex gap-6" role="tablist" aria-label="Monitor detail sections">
          {TABS.map((tab) => (
            <button
              key={tab}
              type="button"
              onClick={() => setActiveTab(tab)}
              role="tab"
              aria-selected={activeTab === tab}
              aria-controls={`soul-panel-${tab}`}
              id={`soul-tab-${tab}`}
              className={`pb-3 pt-1 text-sm font-medium capitalize transition-colors relative ${
                activeTab === tab ? 'text-amber-400' : 'text-gray-400 hover:text-gray-300'
              }`}
            >
              {tab}
              {activeTab === tab && (
                <div className="absolute bottom-0 left-0 right-0 h-0.5 bg-amber-400 rounded-full" />
              )}
            </button>
          ))}
        </nav>
      </div>

      {/* ===================== Overview Tab ===================== */}
      {activeTab === 'overview' && (
        <div
          role="tabpanel"
          id="soul-panel-overview"
          aria-labelledby="soul-tab-overview"
          className="grid grid-cols-1 lg:grid-cols-3 gap-6"
        >
          {/* Left: Recent activity summary */}
          <div className="lg:col-span-2 space-y-6">
            {/* Availability */}
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
              <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                <TrendingUp className="w-5 h-5 text-amber-400" />
                Availability
              </h3>
              <div className="space-y-4">
                <AvailabilityBar label="24 Hours" value={stats.uptime24h} />
                <AvailabilityBar label="7 Days" value={stats.uptime7d} />
                <AvailabilityBar label="30 Days" value={stats.uptime30d} />
              </div>
            </div>

            {/* Recent Checks summary */}
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl overflow-hidden">
              <div className="p-5 border-b border-gray-700/50 flex items-center justify-between">
                <h3 className="text-lg font-semibold text-white flex items-center gap-2">
                  <Clock className="w-5 h-5 text-amber-400" />
                  Recent Checks
                </h3>
                <button
                  onClick={() => setActiveTab('history')}
                  className="text-sm text-amber-400 hover:text-amber-300 transition-colors"
                >
                  View All
                </button>
              </div>
              <JudgmentsList
                judgments={judgments.slice(0, 5)}
                loading={judgmentsLoading && judgments.length === 0}
                error={judgmentsError}
                getStatusIcon={getStatusIcon}
                getStatusTextColor={getStatusTextColor}
                emptyHint={`Click "Check Now" to run the first check`}
              />
            </div>
          </div>

          {/* Right: Quick info */}
          <div className="space-y-6">
            {/* Tags */}
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
              <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                <Tag className="w-5 h-5 text-amber-400" />
                Tags
              </h3>
              <div className="flex flex-wrap gap-2">
                {(soul.tags || []).length > 0 ? (
                  soul.tags?.map(tag => (
                    <span
                      key={tag}
                      className="px-3 py-1.5 bg-gray-800 text-gray-300 rounded-xl text-sm border border-gray-700/50 hover:border-amber-500/30 transition-colors"
                    >
                      {tag}
                    </span>
                  ))
                ) : (
                  <span className="text-sm text-gray-500">No tags</span>
                )}
              </div>
            </div>

            {/* Info */}
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
              <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                <Calendar className="w-5 h-5 text-amber-400" />
                Information
              </h3>
              <div className="space-y-3 text-sm">
                <div className="flex items-center justify-between">
                  <span className="text-gray-400">Monitor ID</span>
                  <span className="text-gray-300 font-mono text-xs">{soul.id}</span>
                </div>
                <div className="flex items-center justify-between">
                  <span className="text-gray-400">Created</span>
                  <span className="text-gray-300">
                    {soul.created_at ? formatDate(soul.created_at) : 'Unknown'}
                  </span>
                </div>
                <div className="flex items-center justify-between">
                  <span className="text-gray-400">Updated</span>
                  <span className="text-gray-300">
                    {soul.updated_at ? formatDate(soul.updated_at) : 'Unknown'}
                  </span>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* ===================== Performance Tab ===================== */}
      {activeTab === 'performance' && (
        <div
          role="tabpanel"
          id="soul-panel-performance"
          aria-labelledby="soul-tab-performance"
          className="grid grid-cols-1 lg:grid-cols-3 gap-6"
        >
          {/* Left: Chart */}
          <div className="lg:col-span-2 space-y-6">
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-6">
              <div className="flex items-center justify-between mb-6">
                <div>
                  <h3 className="text-lg font-semibold text-white flex items-center gap-2">
                    <TrendingUp className="w-5 h-5 text-amber-400" />
                    Response Time & Uptime
                  </h3>
                  <p className="text-sm text-gray-400 mt-1">Performance trends over {RANGE_DESCRIPTIONS[timeRange]}</p>
                </div>
                <select
                  value={timeRange}
                  onChange={(e) => setTimeRange(e.target.value as UptimeRange)}
                  className="bg-gray-800 border border-gray-700/50 rounded-xl px-4 py-2 text-sm text-white focus:outline-none focus:border-amber-500/50"
                >
                  <option value="1h">Last Hour</option>
                  <option value="24h">Last 24 Hours</option>
                  <option value="7d">Last 7 Days</option>
                  <option value="30d">Last 30 Days</option>
                  <option value="90d">Last 90 Days</option>
                  <option value="1y">Last Year</option>
                </select>
              </div>

              {uptimeData.some(d => d.checks > 0) ? (
                <>
                  {/* Chart Bars */}
                  <div className={`h-48 flex items-end justify-between ${uptimeData.length > 60 ? 'gap-px' : uptimeData.length > 30 ? 'gap-1' : 'gap-3'}`}>
                    {uptimeData.map((day) => (
                      <div key={day.key} className="flex-1 flex flex-col items-center gap-2">
                        <div className="w-full flex flex-col gap-1">
                          <div
                            className="w-full bg-emerald-500/80 rounded-t-lg transition-all hover:bg-emerald-400"
                            style={{ height: `${(day.uptime ?? 0) * 1.5}px` }}
                            title={day.uptime === null ? 'No checks' : `Uptime: ${day.uptime}%`}
                          />
                          <div
                            className="w-full bg-amber-500/60 rounded-t-lg transition-all hover:bg-amber-400"
                            style={{ height: `${Math.min(day.responseTime, 100)}px` }}
                            title={`Response: ${day.responseTime * 10}ms`}
                          />
                        </div>
                        <span className="text-xs text-gray-500 h-4 whitespace-nowrap">{day.label}</span>
                      </div>
                    ))}
                  </div>

                  <div className="flex items-center justify-center gap-6 mt-4 pt-4 border-t border-gray-700/50">
                    <div className="flex items-center gap-2">
                      <div className="w-3 h-3 bg-emerald-500/80 rounded" />
                      <span className="text-sm text-gray-400">Uptime %</span>
                    </div>
                    <div className="flex items-center gap-2">
                      <div className="w-3 h-3 bg-amber-500/60 rounded" />
                      <span className="text-sm text-gray-400">Response Time</span>
                    </div>
                  </div>
                </>
              ) : (
                <div className="h-48 flex items-center justify-center">
                  <div className="text-center">
                    <Activity className="w-12 h-12 text-gray-600 mx-auto mb-3" />
                    <p className="text-gray-400">No data available yet</p>
                    <p className="text-sm text-gray-500 mt-1">Results appear here after checks run</p>
                  </div>
                </div>
              )}
            </div>
          </div>

          {/* Right: Availability breakdown */}
          <div className="space-y-6">
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
              <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                <TrendingUp className="w-5 h-5 text-amber-400" />
                Availability Breakdown
              </h3>
              <div className="space-y-4">
                <AvailabilityBar label="24 Hours" value={stats.uptime24h} />
                <AvailabilityBar label="7 Days" value={stats.uptime7d} />
                <AvailabilityBar label="30 Days" value={stats.uptime30d} />
              </div>
            </div>
          </div>
        </div>
      )}

      {/* ===================== History Tab ===================== */}
      {activeTab === 'history' && (
        <div
          role="tabpanel"
          id="soul-panel-history"
          aria-labelledby="soul-tab-history"
        >
          <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl overflow-hidden">
            <div className="p-5 border-b border-gray-700/50 flex items-center justify-between">
              <h3 className="text-lg font-semibold text-white flex items-center gap-2">
                <Clock className="w-5 h-5 text-amber-400" />
                Check History
              </h3>
              <button
                onClick={() => navigate('/judgments')}
                className="text-sm text-amber-400 hover:text-amber-300 transition-colors"
              >
                All Monitors' Checks
              </button>
            </div>
            <JudgmentsList
              judgments={judgments}
              loading={judgmentsLoading && judgments.length === 0}
              error={judgmentsError}
              getStatusIcon={getStatusIcon}
              getStatusTextColor={getStatusTextColor}
              emptyHint={`Click "Check Now" to run the first check`}
            />
          </div>
        </div>
      )}

      {/* ===================== Settings Tab ===================== */}
      {activeTab === 'settings' && (
        <div
          role="tabpanel"
          id="soul-panel-settings"
          aria-labelledby="soul-tab-settings"
          className="grid grid-cols-1 lg:grid-cols-3 gap-6"
        >
          {/* Left: Configuration */}
          <div className="lg:col-span-2 space-y-6">
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
              <div className="flex items-center justify-between mb-4">
                <h3 className="text-lg font-semibold text-white flex items-center gap-2">
                  <Settings2 className="w-5 h-5 text-amber-400" />
                  Configuration
                </h3>
                <button
                  onClick={() => navigate(`/souls/${id}/edit`)}
                  hidden={!can('souls:write')}
                  className="flex items-center gap-2 px-3 py-1.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-lg text-sm transition-all"
                >
                  <Edit3 className="w-3.5 h-3.5" />
                  Edit
                </button>
              </div>
              <div className="space-y-4">
                <ConfigRow icon={Server} label="Type">
                  <span className="text-white font-medium uppercase px-2 py-1 bg-amber-500/10 rounded-lg text-sm">
                    {soul.type}
                  </span>
                </ConfigRow>
                <ConfigRow icon={Timer} label="Interval">
                  <span className="text-white font-medium">{formatInterval(soul.weight)}</span>
                </ConfigRow>
                <ConfigRow icon={Clock} label="Timeout">
                  <span className="text-white font-medium">{formatInterval(soul.timeout)}</span>
                </ConfigRow>
                <ConfigRow icon={MapPin} label="Region">
                  <span className="text-white font-medium">{soul.region || 'global'}</span>
                </ConfigRow>
                {soul.http_config && (
                  <ConfigRow icon={Activity} label="Method">
                    <span className="text-white font-medium">{soul.http_config.method}</span>
                  </ConfigRow>
                )}
              </div>
            </div>

            {/* Danger Zone */}
            <div className="bg-gradient-to-br from-rose-950/40 to-gray-900 border border-rose-700/30 rounded-2xl p-5">
              <h3 className="text-lg font-semibold text-rose-300 mb-4 flex items-center gap-2">
                <AlertTriangle className="w-5 h-5 text-rose-400" />
                Danger Zone
              </h3>
              <div className="space-y-3">
                <div className="flex items-center justify-between p-3 bg-gray-900/50 rounded-xl">
                  <div>
                    <p className="text-white font-medium">
                      {soul.enabled ? 'Pause Monitoring' : 'Resume Monitoring'}
                    </p>
                    <p className="text-sm text-gray-400">
                      {soul.enabled
                        ? 'Temporarily stop checks for this monitor'
                        : 'Resume checks for this monitor'}
                    </p>
                  </div>
                  <button
                    onClick={handleToggleEnabled}
                    hidden={!can('souls:write')}
                    className="flex items-center gap-2 px-4 py-2 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all"
                  >
                    {soul.enabled ? <Pause className="w-4 h-4" /> : <Play className="w-4 h-4" />}
                    {soul.enabled ? 'Pause' : 'Resume'}
                  </button>
                </div>
                <div className="flex items-center justify-between p-3 bg-gray-900/50 rounded-xl">
                  <div>
                    <p className="text-white font-medium">Delete Monitor</p>
                    <p className="text-sm text-gray-400">Permanently remove this monitor and all its data</p>
                  </div>
                  <button
                    onClick={handleDelete}
                    hidden={!can('souls:write')}
                    disabled={isDeleting}
                    className="flex items-center gap-2 px-4 py-2 bg-rose-500/10 hover:bg-rose-500/20 text-rose-400 rounded-xl transition-all disabled:opacity-50"
                  >
                    {isDeleting ? <Loader2 className="w-4 h-4 animate-spin" /> : <Trash2 className="w-4 h-4" />}
                    Delete
                  </button>
                </div>
              </div>
            </div>
          </div>

          {/* Right: Soul metadata */}
          <div className="space-y-6">
            <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
              <h3 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
                <Calendar className="w-5 h-5 text-amber-400" />
                Information
              </h3>
              <div className="space-y-3 text-sm">
                <div className="flex items-center justify-between">
                  <span className="text-gray-400">Monitor ID</span>
                  <span className="text-gray-300 font-mono text-xs">{soul.id}</span>
                </div>
                <div className="flex items-center justify-between">
                  <span className="text-gray-400">Created</span>
                  <span className="text-gray-300">
                    {soul.created_at ? formatDate(soul.created_at) : 'Unknown'}
                  </span>
                </div>
                <div className="flex items-center justify-between">
                  <span className="text-gray-400">Updated</span>
                  <span className="text-gray-300">
                    {soul.updated_at ? formatDate(soul.updated_at) : 'Unknown'}
                  </span>
                </div>
                <div className="flex items-center justify-between">
                  <span className="text-gray-400">Status</span>
                  <span className={soul.enabled ? 'text-emerald-400' : 'text-gray-500'}>
                    {soul.enabled ? 'Active' : 'Disabled'}
                  </span>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={showDeleteDialog}
        title="Delete Monitor"
        message={<>Are you sure you want to delete <strong className="text-[var(--text-primary)]">{soul?.name || 'this monitor'}</strong>? This action cannot be undone. All its check results and alert history will be permanently removed.</>}
        confirmLabel="Delete"
        onConfirm={handleConfirmDelete}
        onCancel={() => setShowDeleteDialog(false)}
        resourceName={soul?.name}
      />
    </div>
  )
}

// ===================== Sub-components =====================

interface StatCardProps {
  label: string
  value: string
  subValue: string
  icon: LucideIcon
  gradient: string
  iconColor: string
  borderColor: string
}

function StatCard({ label, value, subValue, icon: Icon, gradient, iconColor, borderColor }: StatCardProps) {
  return (
    <div className={`bg-gradient-to-br ${gradient} border ${borderColor} rounded-2xl p-5`}>
      <div className="flex items-start justify-between">
        <div>
          <p className="text-gray-400 text-sm font-medium">{label}</p>
          <p className="text-2xl font-bold text-white mt-1">{value}</p>
          <p className="text-sm text-gray-400 mt-1">{subValue}</p>
        </div>
        <div className="w-12 h-12 bg-gray-900/50 rounded-xl flex items-center justify-center">
          <Icon className={`w-6 h-6 ${iconColor}`} />
        </div>
      </div>
    </div>
  )
}

const RANGE_DESCRIPTIONS: Record<UptimeRange, string> = {
  '1h': 'the last hour',
  '24h': 'the last 24 hours',
  '7d': 'the last 7 days',
  '30d': 'the last 30 days',
  '90d': 'the last 90 days',
  '1y': 'the last year',
}

const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']

/** Axis label for a bucket starting at start (ISO time), in the display time zone. */
function bucketLabel(start: string, range: UptimeRange): string {
  const t = zonedParts(start)
  const pad = (n: number) => String(n).padStart(2, '0')
  switch (range) {
    case '1h':
      return `${pad(t.hour)}:${pad(t.minute)}`
    case '24h':
      return `${pad(t.hour)}:00`
    case '7d':
      return WEEKDAYS[t.weekday]
    case '30d':
    case '90d':
    case '1y':
      return `${t.month}/${t.day}`
  }
}

/** Colours by uptime, so 0% does not look healthy. */
function uptimeTone(value: number | null): { text: string; bar: string } {
  if (value === null) return { text: 'text-gray-400', bar: 'bg-gray-500' }
  if (value >= 99) return { text: 'text-emerald-400', bar: 'bg-emerald-500' }
  if (value >= 95) return { text: 'text-amber-400', bar: 'bg-amber-500' }
  return { text: 'text-rose-400', bar: 'bg-rose-500' }
}

function uptimeCardColors(value: number | null): Pick<StatCardProps, 'gradient' | 'iconColor' | 'borderColor'> {
  if (value === null || value >= 99) return { gradient: 'from-emerald-500/20 to-emerald-600/10', iconColor: 'text-emerald-400', borderColor: 'border-emerald-500/20' }
  if (value >= 95) return { gradient: 'from-amber-500/20 to-amber-600/10', iconColor: 'text-amber-400', borderColor: 'border-amber-500/20' }
  return { gradient: 'from-rose-500/20 to-rose-600/10', iconColor: 'text-rose-400', borderColor: 'border-rose-500/20' }
}

function AvailabilityBar({ label, value }: { label: string; value: number | null }) {
  return (
    <div>
      <div className="flex items-center justify-between text-sm mb-1">
        <span className="text-gray-400">{label}</span>
        {value === null
          ? <span className="text-gray-500">No checks</span>
          : <span className={`${uptimeTone(value).text} font-semibold`}>{value}%</span>}
      </div>
      <div className="h-2 bg-gray-700 rounded-full overflow-hidden">
        <div
          className={`h-full rounded-full ${uptimeTone(value).bar}`}
          style={{ width: `${Math.min(value ?? 0, 100)}%` }}
        />
      </div>
    </div>
  )
}

function ConfigRow({ icon: Icon, label, children }: { icon: LucideIcon; label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between py-2 border-b border-gray-700/50 last:border-0">
      <div className="flex items-center gap-2 text-gray-400">
        <Icon className="w-4 h-4" />
        <span className="text-sm">{label}</span>
      </div>
      {children}
    </div>
  )
}

interface JudgmentsListProps {
  judgments: Judgment[]
  loading: boolean
  error: string | null
  getStatusIcon: (status: string) => React.ReactNode
  getStatusTextColor: (status: string) => string
  emptyHint: string
}

function JudgmentsList({ judgments, loading, error, getStatusIcon, getStatusTextColor, emptyHint }: JudgmentsListProps) {
  if (loading) {
    return (
      <div className="flex items-center justify-center py-12">
        <div className="w-8 h-8 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
      </div>
    )
  }

  if (error) {
    return (
      <div className="text-center py-8">
        <p className="text-rose-400">{error}</p>
      </div>
    )
  }

  if (judgments.length === 0) {
    return (
      <div className="text-center py-8">
        <Activity className="w-12 h-12 text-gray-600 mx-auto mb-3" />
        <p className="text-gray-400">No checks yet</p>
        <p className="text-sm text-gray-500 mt-1">{emptyHint}</p>
      </div>
    )
  }

  return (<>
    <div className="divide-y divide-gray-700/50">
      {judgments.map((judgment) => (
        <div
          key={judgment.id}
          className="p-4 flex items-center justify-between hover:bg-gray-800/50 transition-colors"
        >
          <div className="flex items-center gap-4">
            <div className={`w-10 h-10 rounded-xl flex items-center justify-center ${
              judgment.status === 'passed' ? 'bg-emerald-500/10' :
              judgment.status === 'failed' ? 'bg-rose-500/10' : 'bg-amber-500/10'
            }`}>
              {getStatusIcon(judgment.status)}
            </div>
            <div>
              <p className={`font-medium capitalize ${getStatusTextColor(judgment.status)}`}>
                {judgment.status}
              </p>
              {judgment.error && (
                <p className={`text-sm ${judgment.status === 'failed' ? 'text-rose-400' : 'text-gray-400'}`}>{judgment.error}</p>
              )}
              {judgment.region && (
                <p className="text-sm text-gray-500 flex items-center gap-2">
                  <MapPin className="w-3 h-3" />
                  {judgment.region}
                </p>
              )}
            </div>
          </div>
          <div className="text-right">
            <p className="text-white font-mono">
              {judgment.latency > 1000 ? `${(judgment.latency / 1000).toFixed(1)}s` : `${judgment.latency}ms`}
            </p>
            <p className="text-sm text-gray-500">
              {formatTime(judgment.timestamp)}
            </p>
          </div>
        </div>
      ))}
    </div>
    </>
  )
}
