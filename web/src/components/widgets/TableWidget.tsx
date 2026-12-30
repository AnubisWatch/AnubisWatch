import { Link } from 'react-router-dom'
import { useWidgetData } from '../../hooks/useWidgetData'
import { WidgetFrame, type WidgetProps } from './WidgetFrame'

interface Monitor { id: string; name: string; status: string; type: string; target: string; latency_ms: number }

const statuses: Record<string, { name: string; tone: string }> = {
  healthy: { name: 'Up', tone: 'text-emerald-400' },
  unhealthy: { name: 'Down', tone: 'text-rose-400' },
  degraded: { name: 'Degraded', tone: 'text-amber-400' },
  embalmed: { name: 'Maintenance', tone: 'text-violet-400' },
}
/** Problems first. */
const order = ['unhealthy', 'degraded', 'embalmed', 'unknown', 'healthy']

export function TableWidget({ widget, dashboardId, refreshKey }: WidgetProps) {
  const { data, loading, error } = useWidgetData<Monitor[]>(widget, dashboardId, refreshKey)
  const monitors = Array.isArray(data) ? [...data].sort((a, b) => order.indexOf(a.status) - order.indexOf(b.status) || a.name.localeCompare(b.name)) : []

  return (
    <WidgetFrame loading={loading} error={error} empty={false}>
      {monitors.length === 0 ? (
        <p className="flex items-center justify-center h-full text-gray-500 text-sm text-center">
          {data && !Array.isArray(data) ? 'A table shows the list of monitors. Edit this widget and choose "List of monitors".' : 'No monitors yet'}
        </p>
      ) : (
        <div className="overflow-auto h-full">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-gray-700 text-left text-gray-400">
                {['Monitor', 'Status', 'Target', 'Response'].map((column) => <th key={column} className="py-2 px-3 font-medium">{column}</th>)}
              </tr>
            </thead>
            <tbody>
              {monitors.map((monitor) => (
                <tr key={monitor.id} className="border-b border-gray-800/50 hover:bg-gray-800/30 transition-colors text-gray-300">
                  <td className="py-2 px-3"><Link to={`/souls/${monitor.id}`} className="text-white hover:text-amber-400">{monitor.name}</Link></td>
                  <td className={`py-2 px-3 whitespace-nowrap ${statuses[monitor.status]?.tone ?? 'text-gray-400'}`}>{statuses[monitor.status]?.name ?? 'Not checked'}</td>
                  <td className="py-2 px-3 break-all">{monitor.target || '—'}</td>
                  <td className="py-2 px-3 whitespace-nowrap">{monitor.latency_ms > 0 ? `${monitor.latency_ms} ms` : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </WidgetFrame>
  )
}
