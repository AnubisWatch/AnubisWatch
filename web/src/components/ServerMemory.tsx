import type { ReactNode } from 'react'
import { HardDrive, MemoryStick, type LucideIcon } from 'lucide-react'
import { Link } from 'react-router-dom'
import type { ClusterPeer } from '../api/hooks'
import { formatBytes } from '../utils/bytes'

type Memory = ClusterPeer['memory']

/** How much room the disk with a server's data has left. */
export function DiskFree({ disk }: { disk: ClusterPeer['disk'] }) {
  if (!disk) {
    return <span className="text-sm text-gray-500" title="This server did not report it. It may run an older version or be unreachable.">Unknown</span>
  }
  return (
    <span className={`text-sm whitespace-nowrap ${disk.low ? 'text-amber-400' : 'text-gray-400'}`} title={`Free on the disk with this server's data, ${formatBytes(disk.total_bytes)} in all.`}>
      {formatBytes(disk.free_bytes)} free
    </span>
  )
}

/** How much of its memory a server's data needs. */
export function MemoryUse({ memory }: { memory: Memory }) {
  if (!memory) {
    return <span className="text-sm text-gray-500" title="This server did not report it. It may run an older version or be unreachable.">Unknown</span>
  }
  if (!memory.limit_bytes) return <span className="text-sm text-gray-400">{formatBytes(memory.used_bytes)}</span>
  const percent = Math.min(100, Math.round((memory.used_bytes / memory.limit_bytes) * 100))
  return (
    <div className="min-w-32" title="What the data needs. It is held in memory, so it grows with the monitors and the history kept.">
      <p className={`text-sm whitespace-nowrap ${memory.low ? 'text-amber-400' : 'text-gray-400'}`}>
        {formatBytes(memory.used_bytes)} of {formatBytes(memory.limit_bytes)}
      </p>
      <div className="mt-1.5 h-1.5 rounded-full bg-gray-700/60" role="meter" aria-label="Memory needed" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
        <div className={`h-full rounded-full ${memory.low ? 'bg-amber-400' : 'bg-emerald-500'}`} style={{ width: `${percent}%` }} />
      </div>
    </div>
  )
}

interface ServerWarningsProps {
  peers: ClusterPeer[] | null | undefined
  /** Whether nobody would hear of it outside the dashboard. */
  untold?: boolean
}

/** Names the servers that are close to running out of memory or disk space; nothing while there are none. */
export function ServerWarnings({ peers, untold = false }: ServerWarningsProps) {
  const servers = Array.isArray(peers) ? peers : []
  return (
    <>
      <Warning
        icon={HardDrive}
        what="disk space"
        servers={servers}
        low={servers.filter((peer) => peer.disk?.low)}
        reading={(peer) => peer.disk && `${formatBytes(peer.disk.free_bytes)} of ${formatBytes(peer.disk.total_bytes)} are free where it keeps its data.`}
        untold={untold}
      >
        When the disk is full, check results and changes are no longer saved. Free some space or give the server a larger disk.
      </Warning>
      <Warning
        icon={MemoryStick}
        what="memory"
        servers={servers}
        low={servers.filter((peer) => peer.memory?.low)}
        reading={(peer) => peer.memory && `the data needs ${formatBytes(peer.memory.used_bytes)} of ${formatBytes(peer.memory.limit_bytes)}.`}
        untold={untold}
      >
        A server that runs out is stopped by the system, and checks stop with it. Give it more memory, or keep less
        history: lower <code className="text-amber-300">storage.timeseries.retention</code> in the config file and restart.
      </Warning>
    </>
  )
}

interface WarningProps {
  icon: LucideIcon
  what: string
  servers: ClusterPeer[]
  low: ClusterPeer[]
  reading: (peer: ClusterPeer) => ReactNode
  untold: boolean
  children: ReactNode
}

function Warning({ icon: Icon, what, servers, low, reading, untold, children }: WarningProps) {
  if (low.length === 0) return null
  const alone = servers.length === 1
  return (
    <section role="alert" className="flex items-start gap-3 rounded-2xl border border-amber-500/40 bg-amber-500/10 p-5">
      <Icon className="mt-0.5 h-5 w-5 shrink-0 text-amber-400" />
      <div className="min-w-0 text-sm text-gray-300">
        <h2 className="text-base font-semibold text-white">
          {alone ? 'This server is' : low.length === 1 ? 'A server is' : `${low.length} servers are`} running low on {what}
        </h2>
        <ul className="mt-1">
          {low.map((peer) => (
            <li key={peer.id} className="[overflow-wrap:anywhere]">
              {!alone && <span className="font-medium text-white">{peer.name || peer.id}: </span>}
              {reading(peer)}
            </li>
          ))}
        </ul>
        <p className="mt-2 text-gray-400">{children}</p>
        {untold && (
          <p className="mt-2 text-gray-400">
            No channel is told about this. Turn on “Also report server problems” for one under{' '}
            <Link to="/alerts" className="text-amber-400 hover:text-amber-300">Alerts</Link>.
          </p>
        )}
      </div>
    </section>
  )
}
