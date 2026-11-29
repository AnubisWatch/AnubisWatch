import { useEffect, useRef, useState } from 'react'
import { Globe2 } from 'lucide-react'
import { api, type SoulLocation, type SoulLocations } from '../api/client'
import { formatDistanceToNow } from '../utils/date'

interface LocationsPanelProps {
  soulId: string
}

const STATUS_STYLE: Record<string, string> = {
  alive: 'bg-emerald-500/10 text-emerald-300',
  dead: 'bg-rose-500/10 text-rose-300',
  degraded: 'bg-amber-500/10 text-amber-300',
}

function StatusPill({ status }: { status: string }) {
  return (
    <span className={`px-2 py-0.5 rounded-full text-xs ${STATUS_STYLE[status] ?? 'bg-gray-700/40 text-gray-300'}`}>
      {status}
    </span>
  )
}

/**
 * Where a soul is probed from, and what each prober last saw. It appears only
 * when more than one prober reports (necropolis.distribution.redundancy > 1);
 * with a single prober there is nothing to compare.
 */
export function LocationsPanel({ soulId }: LocationsPanelProps) {
  const [locations, setLocations] = useState<SoulLocation[]>([])
  const request = useRef(0)

  useEffect(() => {
    const seq = ++request.current
    const load = async () => {
      try {
        const result = await api.get<SoulLocations>(`/souls/${soulId}/locations`)
        if (seq === request.current) setLocations(result.locations ?? [])
      } catch {
        // Best effort: the panel is an extra, the soul page works without it.
        if (seq === request.current) setLocations([])
      }
    }
    void load()
    const timer = window.setInterval(() => void load(), 30_000)
    return () => {
      request.current += 1
      window.clearInterval(timer)
    }
  }, [soulId])

  if (locations.length < 2) return null

  const disagree = new Set(locations.filter((l) => !l.stale).map((l) => l.status)).size > 1

  return (
    <section
      aria-labelledby="locations-title"
      className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-6 space-y-4"
    >
      <div className="flex items-center justify-between gap-3">
        <h2 id="locations-title" className="text-lg font-semibold text-white flex items-center gap-2">
          <Globe2 className="w-5 h-5 text-sky-300" />
          Locations
        </h2>
        {disagree && (
          <span className="text-xs text-amber-300" data-testid="locations-disagree">
            Probers disagree
          </span>
        )}
      </div>
      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <thead>
            <tr className="text-left text-gray-500">
              <th className="py-2 pr-4 font-medium">Prober</th>
              <th className="py-2 pr-4 font-medium">Region</th>
              <th className="py-2 pr-4 font-medium">Result</th>
              <th className="py-2 pr-4 font-medium">Latency</th>
              <th className="py-2 font-medium">Checked</th>
            </tr>
          </thead>
          <tbody>
            {locations.map((l) => (
              <tr key={l.jackal_id} className="border-t border-gray-700/40" data-testid={`location-${l.jackal_id}`}>
                <td className="py-2 pr-4 text-white">
                  {l.jackal_id}
                  {l.primary && <span className="ml-2 text-xs text-gray-500">primary</span>}
                </td>
                <td className="py-2 pr-4 text-gray-300">{l.region || '—'}</td>
                <td className="py-2 pr-4"><StatusPill status={l.status} /></td>
                <td className="py-2 pr-4 text-gray-300 tabular-nums">{l.latency_ms} ms</td>
                <td className={`py-2 ${l.stale ? 'text-amber-300' : 'text-gray-300'}`}>
                  {formatDistanceToNow(l.checked_at)}
                  {l.stale && <span className="ml-2 text-xs">stale</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-gray-500">
        The primary's status is the quorum result. A stale result is older than two check intervals and no longer
        counts towards it.
      </p>
    </section>
  )
}
