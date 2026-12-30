import { useMemo, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Server,
  Zap,
  Shield,
  RefreshCw,
  Plus,
  Target,
  BarChart3,
  Globe,
  ArrowUpRight,
  Clock,
  Download
} from 'lucide-react'
import { useAuth, useChannels, useRules, useSouls, useStats, useClusterStatus, useClusterPeers, useActivity } from '../api/hooks'
import { useDisplayTimeZone, zonedParts } from '../utils/date'
import { Link } from 'react-router-dom'
import {
  AreaChart,
  Area,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
  BarChart,
  Bar
} from 'recharts'
import { EventsFeed } from '../components/EventsFeed'
import { GettingStarted } from '../components/GettingStarted'
import { nobodyIsTold } from '../utils/serverAlerts'
import { PageHeader } from '../components/PageHeader'
import { ServerWarnings } from '../components/ServerMemory'
import { useSafeTimeout } from '../hooks/useSafeTimeout'
import { useCan } from '../utils/permissions'
import { getStatusColor, getStatusLabel, getStatusText } from '../utils/statusUtils'

interface SystemStatus {
  name: string
  status: 'operational' | 'degraded' | 'down' | 'unknown'
  value: string
  icon: typeof Server
  color: string
}

type StatCardColor = 'amber' | 'emerald' | 'rose' | 'blue' | 'gold' | 'turquoise' | 'carnelian' | 'lapis'

interface StatCardProps {
  title: string
  value: string | number
  subtext: string
  icon: typeof Server
  color: StatCardColor
}

const StatCard = ({ title, value, subtext, icon: Icon, color }: StatCardProps) => {
  const colors: Record<StatCardColor, string> = {
    amber: 'from-amber-500/20 to-amber-600/10 border-amber-500/20 text-amber-400',
    emerald: 'from-emerald-500/20 to-emerald-600/10 border-emerald-500/20 text-emerald-400',
    rose: 'from-rose-500/20 to-rose-600/10 border-rose-500/20 text-rose-400',
    blue: 'from-blue-500/20 to-blue-600/10 border-blue-500/20 text-blue-400',
    // Ancient Egypt colors
    gold: 'from-[#D4AF37]/20 to-[#B8860B]/10 border-[#D4AF37]/30 text-[#F4D03F]',
    turquoise: 'from-[#40E0D0]/20 to-[#20B2AA]/10 border-[#40E0D0]/30 text-[#40E0D0]',
    carnelian: 'from-[#B7410E]/20 to-[#8B0000]/10 border-[#B7410E]/30 text-[#CD5C5C]',
    lapis: 'from-[#1E3A5F]/40 to-[#0f172a]/20 border-[#1E3A5F]/40 text-[#60A5FA]',
  }

  return (
    <div className={`bg-gradient-to-br ${colors[color]} border rounded-2xl p-4 sm:p-5`}>
      <div className="flex items-start justify-between gap-2">
        <p className="text-gray-400 text-sm font-medium">{title}</p>
        <Icon className="w-5 h-5 shrink-0" />
      </div>
      <p className="text-2xl sm:text-3xl font-bold text-white mt-2">{value}</p>
      <p className="text-gray-500 text-xs mt-1">{subtext}</p>
    </div>
  )
}

export function Dashboard() {
  // The chart's hours follow Settings → Timezone.
  useDisplayTimeZone()
  const later = useSafeTimeout()
  const { souls, loading: soulsLoading, error: soulsError, refetch: refetchSouls } = useSouls()
  const { data: statsData, error: statsError, refetch: refetchStats } = useStats()
  const { data: clusterData, error: clusterError } = useClusterStatus()
  const { data: peers, refetch: refetchPeers } = useClusterPeers()
  const { data: activity, refetch: refetchActivity } = useActivity('24h')
  const { rules, loading: rulesLoading } = useRules()
  const { channels, loading: channelsLoading, error: channelsError } = useChannels()
  const { user } = useAuth()
  const can = useCan()
  const [refreshing, setRefreshing] = useState(false)

  const handleRefresh = async () => {
    setRefreshing(true)
    await Promise.allSettled([refetchSouls(), refetchStats(), refetchActivity(), refetchPeers()])
    later(() => setRefreshing(false), 500)
  }

  const handleExportPDF = () => {
    window.print()
  }

  const soulList = useMemo(() => Array.isArray(souls) ? souls : [], [souls])

  const stats = useMemo(() => {
    const soulsArray = soulList
    const total = soulsArray.length
    const healthy = soulsArray.filter(s => s.enabled && s.status === 'healthy').length
    const failed = soulsArray.filter(s => s.enabled && s.status === 'unhealthy').length
    const enabled = soulsArray.filter(s => s.enabled).length

    return {
      total,
      healthy,
      failed,
      enabled,
      checksToday: statsData?.judgments?.today || 0,
      avgLatency: Math.round(statsData?.judgments?.avg_latency_ms || 0)
    }
  }, [soulList, statsData])

  const chartData = useMemo(() => (activity?.points ?? []).map(point => ({
    time: `${String(zonedParts(point.start).hour).padStart(2, '0')}:00`,
    // null leaves a gap: an hour without checks is not an hour at 0 ms.
    latency: point.checks > 0 ? Math.round(point.avg_latency_ms) : null,
    passed: point.up,
    failed: point.failures,
  })), [activity])
  const hasActivity = chartData.some(point => point.latency !== null)

  const failingChannels = channels.filter(channel => channel.enabled && channel.delivery?.failing_since).length
  // Nothing is operational before the server has said so.
  const unknown = (failed: unknown) => ({ status: 'unknown' as const, value: failed ? 'Unavailable' : 'Loading…', color: 'text-gray-400' })
  const systemStatus: SystemStatus[] = [
    {
      name: 'Probe Engine',
      // A monitor being down is the engine doing its job, not a fault in it.
      status: 'operational',
      value: `${stats.checksToday.toLocaleString()} checks`,
      icon: Activity,
      color: 'text-emerald-400',
      ...(!statsData && unknown(statsError)),
    },
    {
      name: clusterData?.is_clustered ? 'Cluster' : 'Standalone',
      // A clustered node without a leader cannot accept writes.
      status: clusterError ? 'down' : clusterData?.is_clustered && !clusterData.leader ? 'degraded' : 'operational',
      value: clusterError ? 'Unreachable' : clusterData?.is_clustered ? `${(clusterData.peer_count ?? 0) + 1} nodes` : 'Active',
      icon: Globe,
      color: clusterError ? 'text-rose-400' : 'text-blue-400',
      ...(!clusterData && !clusterError && unknown(false)),
    },
    {
      name: 'Storage',
      // The overview is read from storage, so its failure is the signal.
      status: statsError ? 'down' : 'operational',
      value: statsError ? 'Unavailable' : 'Healthy',
      icon: Server,
      color: statsError ? 'text-rose-400' : 'text-purple-400',
      ...(!statsData && !statsError && unknown(false)),
    },
    {
      name: 'Alerts',
      // A channel that accepts nothing now is a problem; a send that failed
      // once and was delivered later is not.
      status: failingChannels > 0 ? 'degraded' : 'operational',
      value: failingChannels > 0
        ? `${failingChannels} channel${failingChannels === 1 ? '' : 's'} not delivering`
        : `${statsData?.alerts?.sent_alerts ?? 0} sent`,
      icon: Shield,
      color: failingChannels > 0 ? 'text-amber-400' : 'text-emerald-400',
      ...(failingChannels === 0 && (!statsData || (channels.length === 0 && (channelsLoading || channelsError))) && unknown(statsError || channelsError)),
    },
  ]

  // Problems first, then in the order of the Monitors page.
  const urgency = (soul: (typeof souls)[number]) => !soul.enabled ? 3 : soul.status === 'unhealthy' ? 0 : soul.status === 'degraded' ? 1 : 2
  const recentSouls = [...soulList].sort((a, b) => urgency(a) - urgency(b)).slice(0, 5)
  // Until the monitors are here, "0" and "Nothing is down" would be untrue.
  const soulsUnknown = soulList.length === 0 && (soulsLoading || Boolean(soulsError))
  const unknownText = soulsError ? 'Could not be loaded' : 'Loading…'
  const setupLoading = soulsLoading || rulesLoading || channelsLoading

  return (
    <div className="space-y-8 animate-fade-in">
      {/* Background Effects */}
      <div className="fixed inset-0 pointer-events-none overflow-hidden">
        <div className="absolute top-0 left-1/4 w-96 h-96 bg-amber-500/5 rounded-full blur-[100px]" />
        <div className="absolute bottom-0 right-1/4 w-96 h-96 bg-blue-500/5 rounded-full blur-[100px]" />
      </div>

      <PageHeader title="Overview" lore="Hall of Judgment" description="The state of everything you monitor, right now.">
          <button
            onClick={handleExportPDF}
            className="p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all"
            aria-label="Export dashboard as PDF"
          >
            <Download className="w-5 h-5" />
          </button>
          <button
            onClick={handleRefresh}
            className={`p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all ${refreshing ? 'animate-spin' : ''}`}
            aria-label="Refresh dashboard"
          >
            <RefreshCw className="w-5 h-5" />
          </button>
          <Link
            to="/souls?new=1"
            hidden={!can('souls:write')}
            className="flex items-center gap-2 px-4 py-2.5 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-all font-medium shadow-lg shadow-amber-600/20"
          >
            <Plus className="w-5 h-5" />
            Add Monitor
          </Link>
      </PageHeader>

      <ServerWarnings peers={peers} untold={nobodyIsTold(user, { channels, loading: channelsLoading, error: channelsError })} />

      {!setupLoading && !soulsError && (
        <GettingStarted
          hasMonitor={soulList.length > 0}
          hasChannel={channels.length > 0}
          hasRule={rules.length > 0}
        />
      )}

      {/* Stats Grid - Ancient Egypt themed */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <StatCard
          title="Monitors"
          value={soulsUnknown ? '—' : stats.total}
          subtext={soulsUnknown ? unknownText : stats.total === stats.enabled ? 'All being checked' : `${stats.total - stats.enabled} paused`}
          icon={Target}
              color="gold"
        />
        <StatCard
          title="Healthy"
          value={soulsUnknown ? '—' : stats.healthy}
          subtext={soulsUnknown ? unknownText : 'Responding normally'}
          icon={CheckCircle2}
          color="turquoise"
        />
        <StatCard
          title="Down"
          value={soulsUnknown ? '—' : stats.failed}
          subtext={soulsUnknown ? unknownText : stats.failed > 0 ? 'Need attention' : 'Nothing is down'}
          icon={AlertTriangle}
          color={stats.failed > 0 ? 'rose' : 'emerald'}
        />
        <StatCard
          title="Average response"
          value={stats.checksToday === 0 ? '—' : `${stats.avgLatency} ms`}
          subtext="Last 24 hours"
          icon={Zap}
          color="blue"
        />
      </div>

      {/* Main Content */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
        {/* Chart Section */}
        <div className="lg:col-span-2 bg-gradient-to-br from-gray-900 to-gray-800/50
                        border border-gray-700/50 rounded-2xl p-6 transition-all duration-700 delay-500
                        opacity-100 translate-y-0">
          <div className="flex items-center justify-between mb-6">
            <div>
              <h2 className="text-xl font-semibold text-white flex items-center gap-2">
                <BarChart3 className="w-5 h-5 text-amber-400" />
                Activity Overview
              </h2>
              <p className="text-sm text-gray-500 mt-1">Response time and checks per hour, last 24 hours</p>
            </div>
            <div className="flex items-center gap-2">
              <span className="flex items-center gap-1.5 text-sm text-gray-400">
                <span className="w-2 h-2 rounded-full bg-emerald-500" />
                Checks: {statsData ? stats.checksToday : '—'}
              </span>
            </div>
          </div>

          {/* Charts */}
          {!hasActivity ? (
            <p className="py-24 text-center text-sm text-gray-500">The charts fill in as checks run.</p>
          ) : (
          <div className="space-y-12">
            {/* Latency Chart */}
            <div className="h-64">
              <h3 className="text-sm font-medium text-gray-400 mb-3 flex items-center gap-2">
                <Clock className="w-4 h-4" />
                Average response time (ms)
              </h3>
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={chartData}>
                  <defs>
                    <linearGradient id="latencyGradient" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="#f59e0b" stopOpacity={0.3}/>
                      <stop offset="95%" stopColor="#f59e0b" stopOpacity={0}/>
                    </linearGradient>
                  </defs>
                  <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
                  <XAxis
                    dataKey="time"
                    stroke="#6b7280"
                    fontSize={12}
                    tickLine={false}
                  />
                  <YAxis
                    stroke="#6b7280"
                    fontSize={12}
                    tickLine={false}
                    axisLine={false}
                  />
                  <Tooltip
                    contentStyle={{
                      backgroundColor: '#1f2937',
                      border: '1px solid #374151',
                      borderRadius: '8px',
                      color: '#fff'
                    }}
                  />
                  <Area
                    type="monotone"
                    dataKey="latency"
                    name="Response (ms)"
                    stroke="#f59e0b"
                    strokeWidth={2}
                    dot={{ r: 2, fill: '#f59e0b' }}
                    fill="url(#latencyGradient)"
                  />
                </AreaChart>
              </ResponsiveContainer>
            </div>

            {/* Checks Chart */}
            <div className="h-48">
              <h3 className="text-sm font-medium text-gray-400 mb-3 flex items-center gap-2">
                <Activity className="w-4 h-4" />
                Checks per hour (passed and failed)
              </h3>
              <ResponsiveContainer width="100%" height="100%">
                <BarChart data={chartData}>
                  <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
                  <XAxis
                    dataKey="time"
                    stroke="#6b7280"
                    fontSize={12}
                    tickLine={false}
                  />
                  <YAxis
                    stroke="#6b7280"
                    fontSize={12}
                    tickLine={false}
                    axisLine={false}
                  />
                  <Tooltip
                    contentStyle={{
                      backgroundColor: '#1f2937',
                      border: '1px solid #374151',
                      borderRadius: '8px',
                      color: '#fff'
                    }}
                  />
                  <Bar dataKey="passed" name="Passed" stackId="checks" fill="#10b981" />
                  <Bar dataKey="failed" name="Failed" stackId="checks" fill="#f43f5e" radius={[4, 4, 0, 0]} />
                </BarChart>
              </ResponsiveContainer>
            </div>
          </div>
          )}
        </div>

        {/* Right Column */}
        <div className="space-y-4 transition-all duration-700 delay-600 opacity-100 translate-y-0">
          {/* System Status */}
          <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl p-5">
            <h2 className="text-lg font-semibold text-white mb-4 flex items-center gap-2">
              <Shield className="w-5 h-5 text-emerald-400" />
              System Status
            </h2>
            <div className="space-y-3">
              {systemStatus.map((service, i) => {
                const Icon = service.icon
                return (
                  <div
                    key={service.name}
                    className="flex items-center justify-between gap-3 p-3 rounded-xl bg-gray-800/30
                               hover:bg-gray-800/50 transition-all duration-300 group"
                    style={{ animationDelay: `${i * 100}ms` }}
                  >
                    <div className="flex items-center gap-3">
                      <div className={`w-10 h-10 rounded-lg bg-gray-800 flex items-center justify-center
                                      group-hover:scale-110 transition-transform`}>
                        <Icon className={`w-5 h-5 ${service.color}`} />
                      </div>
                      <div>
                        <p className="text-sm font-medium text-white">{service.name}</p>
                        <p className={`text-xs ${service.color}`}>
                          {service.status.charAt(0).toUpperCase() + service.status.slice(1)}
                        </p>
                      </div>
                    </div>
                    <span className="text-xs text-gray-500 text-right">{service.value}</span>
                  </div>
                )
              })}
            </div>
          </div>

          {/* Recent Events */}
          <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl p-5">
            <div className="flex items-center justify-between mb-4">
              <h2 className="text-lg font-semibold text-white flex items-center gap-2">
                <Activity className="w-5 h-5 text-blue-400" />
                Real-time Events
              </h2>
              <span className="text-xs text-gray-500">Live</span>
            </div>
            <EventsFeed maxEvents={5} />
          </div>

          {/* Monitors */}
          <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl p-5">
            <div className="flex items-center justify-between mb-4">
              <h2 className="text-lg font-semibold text-white flex items-center gap-2">
                <Server className="w-5 h-5 text-amber-400" />
                Monitors
              </h2>
              <Link to="/souls" className="text-sm text-amber-400 hover:text-amber-300">
                View All
              </Link>
            </div>
            <div className="space-y-2">
              {recentSouls.length === 0 ? (
                <p className="text-sm text-gray-500 text-center py-4">{soulsUnknown ? unknownText : 'No monitors yet'}</p>
              ) : (
                recentSouls.map((soul) => (
                  <Link
                    key={soul.id}
                    to={`/souls/${soul.id}`}
                    className="flex items-center gap-3 p-3 rounded-xl bg-gray-800/30
                               hover:bg-gray-800/50 transition-all group"
                  >
                    <div className={`w-8 h-8 rounded-lg flex items-center justify-center
                                    ${soul.enabled ? 'bg-gray-800' : 'bg-gray-700'}`}>
                      <div className={`w-2 h-2 rounded-full ${soul.enabled ? getStatusColor(soul.status) : 'bg-gray-500'}`} />
                    </div>
                    <div className="flex-1 min-w-0">
                      <p className="text-sm font-medium text-white truncate">{soul.name}</p>
                      <p className="text-xs text-gray-500 truncate">{soul.target}</p>
                    </div>
                    <span className={`text-xs font-medium ${soul.enabled ? getStatusText(soul.status) : 'text-gray-500'}`}>
                      {soul.enabled ? getStatusLabel(soul.status) : 'Paused'}
                    </span>
                    <ArrowUpRight className="w-4 h-4 text-gray-500 group-hover:text-amber-400 transition-colors" />
                  </Link>
                ))
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
