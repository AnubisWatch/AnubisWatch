import { MemoryStick } from 'lucide-react'
import { Link } from 'react-router-dom'
import type { ClusterPeer } from '../api/hooks'
import { formatBytes } from '../utils/bytes'

type Memory = ClusterPeer['memory']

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

interface MemoryWarningProps {
  peers: ClusterPeer[] | null | undefined
  /** Whether nobody would hear of it outside the dashboard. */
  untold?: boolean
}

/** Names the servers that are close to running out of memory; nothing while there are none. */
export function MemoryWarning({ peers, untold = false }: MemoryWarningProps) {
  const low = (Array.isArray(peers) ? peers : []).filter((peer) => peer.memory?.low)
  if (low.length === 0) return null
  const alone = peers?.length === 1
  return (
    <section role="alert" className="flex items-start gap-3 rounded-2xl border border-amber-500/40 bg-amber-500/10 p-5">
      <MemoryStick className="mt-0.5 h-5 w-5 shrink-0 text-amber-400" />
      <div className="min-w-0 text-sm text-gray-300">
        <h2 className="text-base font-semibold text-white">
          {alone ? 'This server is' : low.length === 1 ? 'A server is' : `${low.length} servers are`} running low on memory
        </h2>
        <ul className="mt-1">
          {low.map((peer) => peer.memory && (
            <li key={peer.id} className="[overflow-wrap:anywhere]">
              {!alone && <span className="font-medium text-white">{peer.name || peer.id}: </span>}
              the data needs {formatBytes(peer.memory.used_bytes)} of {formatBytes(peer.memory.limit_bytes)}.
            </li>
          ))}
        </ul>
        <p className="mt-2 text-gray-400">
          A server that runs out is stopped by the system, and checks stop with it. Give it more memory, or keep less
          history: lower <code className="text-amber-300">storage.timeseries.retention</code> in the config file and restart.
        </p>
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
