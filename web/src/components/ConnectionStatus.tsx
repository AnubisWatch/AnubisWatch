import { useWebSocket } from '../hooks/webSocketContext'

/** Whether the page updates by itself. It sat over the tables' buttons before. */
export function ConnectionStatus() {
  const { connected } = useWebSocket()
  return (
    <div
      role="status"
      title={connected ? 'This page updates by itself' : 'Live updates are not connected; the page may be out of date'}
      className={`flex items-center gap-2 rounded-full border px-2.5 py-1 text-xs font-medium ${
        connected
          ? 'border-emerald-500/20 bg-emerald-500/10 text-emerald-400'
          : 'border-amber-500/20 bg-amber-500/10 text-amber-400'
      }`}
    >
      <span className={`h-2 w-2 rounded-full ${connected ? 'bg-emerald-400' : 'bg-amber-400'}`} />
      <span className="hidden sm:inline">{connected ? 'Live' : 'Offline'}</span>
    </div>
  )
}
