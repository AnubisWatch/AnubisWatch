import { useState } from 'react'
import {
  ArrowUpCircle,
  Network,
  Crown,
  Server,
  CheckCircle2,
  XCircle,
  Activity,
  Database,
  MemoryStick,
  RefreshCw,
  Globe,
  Terminal,
  AlertCircle
} from 'lucide-react'
import { useAuth, useChannels, useClusterStatus, useClusterPeers, useStats, type ClusterPeer } from '../api/hooks'
import { formatDistanceToNow } from '../utils/date'
import { getClusterStatusColor, getClusterStatusTextColor } from '../utils/statusUtils'
import { useSafeTimeout } from '../hooks/useSafeTimeout'
import { nobodyIsTold } from '../utils/serverAlerts'
import { PageHeader } from '../components/PageHeader'
import { DiskFree, MemoryUse, ServerWarnings } from '../components/ServerMemory'
import { formatBytes } from '../utils/bytes'
import { pendingUpdate } from '../utils/versions'

// The commands of docs/deployment/guide.md, "Multi-Node Cluster".
const setupCommands = [
  { text: '1. On this server. Its monitors and accounts become the cluster\'s, and it prints the exact command for the others.', command: 'sudo anubis cluster init' },
  { text: '2. On each of the other two servers, with the printed token:', command: 'curl -fsSL https://raw.githubusercontent.com/AnubisWatch/anubiswatch/main/install.sh | ANUBIS_JOIN=<token> bash' },
]
const manageCommands = [
  { text: 'Add a server: print the join token, then join with it on the new server.', command: 'sudo anubis cluster token' },
  { text: 'Remove a server:', command: 'sudo anubis banish <node>' },
  { text: 'Back up the data:', command: 'sudo anubis backup create' },
  { text: 'Update, one server at a time:', command: 'sudo anubis upgrade' },
]

export function Cluster() {
  const later = useSafeTimeout()
  const [refreshing, setRefreshing] = useState(false)

  const {
    data: clusterData,
    loading: clusterLoading,
    error: clusterError,
    refetch: refetchCluster
  } = useClusterStatus()

  const {
    data: peersData,
    loading: peersLoading,
    error: peersError,
    refetch: refetchPeers
  } = useClusterPeers()

  const handleRefresh = async () => {
    setRefreshing(true)
    await Promise.allSettled([refetchCluster(), refetchPeers()])
    later(() => setRefreshing(false), 500)
  }

  // Default values when data is not available
  const isClustered = clusterData?.is_clustered ?? false
  const nodeId = clusterData?.node_id || 'standalone'
  const state = clusterData?.state || 'solo'
  const term = clusterData?.term || 0

  const nodes: ClusterPeer[] = peersData && peersData.length > 0 ? peersData : [
    {
      id: nodeId,
      name: nodeId,
      address: 'localhost',
      state: state,
      last_contact: 'now',
      is_leader: true,
      region: '',
    }
  ]

  const { data: overview } = useStats()
  const channels = useChannels()
  const { user } = useAuth()
  const stats = {
    total_checks: overview?.judgments?.today?.toLocaleString() ?? '—',
    active_souls: overview?.souls?.total?.toLocaleString() ?? '—',
  }
  // The API reports RFC 3339 timestamps; anything else is shown as given.
  const lastContact = (value: string) => {
    const parsed = Date.parse(value)
    return Number.isNaN(parsed) ? value : formatDistanceToNow(value)
  }
  const healthyState = (value: string) => value === 'leader' || value === 'follower' || value === 'standalone' || value === 'solo'

  const healthyNodes = nodes.filter((node) => healthyState(node.state)).length
  const leader = nodes.find((node) => node.state === 'leader')
  const ownMemory = nodes[0].memory
  const update = isClustered ? pendingUpdate(nodes) : null
  const summary = isClustered
    ? [
        { label: 'Healthy servers', value: `${healthyNodes} of ${nodes.length}`, icon: Server, color: healthyNodes === nodes.length ? 'text-emerald-400' : 'text-amber-400' },
        { label: 'Leader', value: leader?.name || leader?.id || clusterData?.leader || 'None', icon: Crown, color: 'text-amber-400' },
        { label: 'Monitors', value: stats.active_souls, icon: Database, color: 'text-white' },
        { label: 'Raft term', value: String(term), icon: Activity, color: 'text-white' },
      ]
    : [
        { label: 'Mode', value: 'Standalone', icon: Server, color: 'text-white' },
        { label: 'Monitors', value: stats.active_souls, icon: Database, color: 'text-white' },
        { label: "Today's Checks", value: stats.total_checks, icon: Activity, color: 'text-white' },
        ...(ownMemory ? [{
          label: 'Memory needed',
          value: ownMemory.limit_bytes ? `${formatBytes(ownMemory.used_bytes)} of ${formatBytes(ownMemory.limit_bytes)}` : formatBytes(ownMemory.used_bytes),
          icon: MemoryStick,
          color: ownMemory.low ? 'text-amber-400' : 'text-white',
        }] : []),
      ]

  return (
    <div className="space-y-8">
      {/* Header */}
      <PageHeader title="Cluster" lore="Necropolis" description={isClustered ? 'Servers that share the monitors and take over for each other.' : 'This server runs on its own. Add servers to keep monitoring when one fails.'}>
          <button
            onClick={handleRefresh}
            className={`p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all ${refreshing ? 'animate-spin' : ''}`}
            aria-label="Refresh cluster status"
          >
            <RefreshCw className="w-5 h-5" />
          </button>
      </PageHeader>

      {clusterLoading || peersLoading ? (
        <div className="flex items-center justify-center py-32" role="status" aria-label="Loading cluster status">
          <div className="w-10 h-10 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
        </div>
      ) : clusterError || peersError ? (
        <div className="text-center py-16">
          <AlertCircle className="w-12 h-12 text-rose-500 mx-auto mb-4" />
          <p className="text-gray-400">{clusterError || peersError}</p>
          <button
            onClick={handleRefresh}
            className="mt-4 px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg transition-colors"
          >
            Try Again
          </button>
        </div>
      ) : (
        <>
      <ServerWarnings peers={nodes} untold={nobodyIsTold(user, channels)} />

      {update && (
        <section role="status" className="flex items-start gap-3 rounded-2xl border border-sky-500/40 bg-sky-500/10 p-5">
          <ArrowUpCircle className="mt-0.5 h-5 w-5 shrink-0 text-sky-400" />
          <div className="min-w-0 text-sm text-gray-300 [overflow-wrap:anywhere]">
            <h2 className="text-base font-semibold text-white">The update to {update.newest} is not finished</h2>
            <p className="mt-1">
              Still on an older version: <span className="font-medium text-white">{update.behind.map((node) => node.name || node.id).join(', ')}</span>.
              Run <code className="text-sky-300">sudo anubis upgrade</code> there, one server at a time.
            </p>
          </div>
        </section>
      )}

      {/* Summary */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        {summary.map(({ label, value, icon: Icon, color }) => (
          <div key={label} className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
            <div className="flex items-start justify-between gap-3">
              <div className="min-w-0">
                <p className="text-gray-400 text-sm font-medium">{label}</p>
                <p className={`text-xl font-bold mt-1 [overflow-wrap:anywhere] ${color}`}>{value}</p>
              </div>
              <Icon className={`hidden sm:block w-5 h-5 shrink-0 ${color}`} />
            </div>
          </div>
        ))}
      </div>

      {/* Servers; a standalone server has nothing to compare with */}
      {isClustered && (
      <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl overflow-x-auto">
        <div className="p-5 border-b border-gray-700/50 flex items-center justify-between">
          <h2 className="text-lg font-semibold text-white flex items-center gap-2">
            <Network className="w-5 h-5 text-amber-400" />
            Servers in the cluster
          </h2>
          <span className="text-sm text-gray-400">{nodes.length} server{nodes.length !== 1 ? 's' : ''}</span>
        </div>
        <table className="w-full">
          <thead className="bg-gray-800/50">
            <tr>
              <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Node</th>
              <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Status</th>
              <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Role</th>
              <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Memory</th>
              <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Disk</th>
              <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Address</th>
              <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Last Contact</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-gray-700/50">
            {nodes.map((node) => (
              <tr key={node.id} className="hover:bg-gray-800/30 transition-colors">
                <td className="px-6 py-4">
                  <div className="flex items-center gap-3">
                    <div className={`w-2 h-2 rounded-full ${getClusterStatusColor(healthyState(node.state) ? 'healthy' : 'unhealthy')}`} />
                    <div>
                      <p className="font-semibold text-white flex items-center gap-2 whitespace-nowrap">
                        {node.id}
                        {node.id === nodeId && <span className="px-2 py-0.5 bg-amber-500/10 text-amber-400 text-xs rounded font-medium">This server</span>}
                      </p>
                      {(node.version || node.region) && <p className="text-xs text-gray-500 mt-0.5">{[node.version, node.region].filter(Boolean).join(' · ')}</p>}
                    </div>
                  </div>
                </td>
                <td className="px-6 py-4">
                  <span className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-xs font-semibold ${getClusterStatusTextColor(healthyState(node.state) ? 'healthy' : 'unhealthy')} bg-gray-800`}>
                    {healthyState(node.state) ? <CheckCircle2 className="w-3.5 h-3.5" /> : <XCircle className="w-3.5 h-3.5" />}
                    {healthyState(node.state) ? 'Healthy' : 'Not responding'}
                  </span>
                </td>
                <td className="px-6 py-4">
                  <span className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-xs font-semibold ${
                    node.state === 'leader'
                      ? 'bg-amber-500/10 text-amber-400'
                      : 'bg-gray-800 text-gray-400'
                  }`}>
                    {node.state === 'leader' && <Crown className="w-3.5 h-3.5" />}
                    <span className="capitalize">{node.state}</span>
                  </span>
                </td>
                <td className="px-6 py-4">
                  <MemoryUse memory={node.memory} />
                </td>
                <td className="px-6 py-4">
                  <DiskFree disk={node.disk} />
                </td>
                <td className="px-6 py-4">
                  <div className="flex items-center gap-2 text-gray-400">
                    <Globe className="w-4 h-4" />
                    <span className="text-sm">{node.address || 'localhost'}</span>
                  </div>
                </td>
                <td className="px-6 py-4">
                  <span className="text-sm text-gray-400 whitespace-nowrap">{lastContact(node.last_contact)}</span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      )}

      {/* Commands */}
      <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl p-6">
        <h2 className="text-lg font-semibold text-white flex items-center gap-2">
          <Terminal className="w-5 h-5 text-emerald-400" />
          {isClustered ? 'Manage the cluster' : 'Set up a cluster'}
          <span className="px-2 py-0.5 rounded-md bg-amber-500/10 text-amber-400 text-xs font-medium">Experimental</span>
        </h2>
        <p className="text-sm text-gray-400 mt-2">
          {isClustered
            ? 'Run these on a server of the cluster.'
            : 'With three servers, monitoring goes on when one fails. They must reach each other on TCP port 7946; keep that port closed to everyone else.'}
        </p>
        <ol className="mt-4 space-y-4">
          {(isClustered ? manageCommands : setupCommands).map((step) => (
            <li key={step.command}>
              <p className="text-sm text-gray-300">{step.text}</p>
              <code className="mt-1 block overflow-x-auto rounded-lg border border-gray-700/50 bg-gray-950 px-3 py-2 text-sm text-emerald-400">{step.command}</code>
            </li>
          ))}
        </ol>
      </div>
        </>
      )}
    </div>
  )
}
