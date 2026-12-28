import { useCallback, useEffect, useRef } from 'react'
import { useWebSocket, type WebSocketMessage } from './webSocketContext'

/** Shortest time between two refreshes during a steady stream of events. */
const MIN_GAP_MS = 5000

/**
 * Re-fetches data when a relevant WebSocket event arrives, so lists and stats
 * update live instead of only after a manual action. A burst of judgments
 * triggers a single refetch, not one per message, and a steady stream one every
 * few seconds: waiting for a pause would never refresh a busy installation.
 * Events missed while the connection was down are caught up on reconnect.
 *
 * Outside a WebSocketProvider (e.g. isolated component tests) the context
 * default never changes, so this is a no-op.
 */
export function useRealtimeRefresh(
  eventTypes: readonly WebSocketMessage['type'][],
  refetch: () => void | Promise<unknown>,
  debounceMs = 750,
  isRelevant?: (message: WebSocketMessage) => boolean
) {
  const { lastMessage, connected } = useWebSocket()
  const refetchRef = useRef(refetch)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const isRelevantRef = useRef(isRelevant)
  const lastRunRef = useRef(-Infinity)
  const wasConnectedRef = useRef<boolean | null>(null)
  const typesKey = eventTypes.join(',')

  useEffect(() => {
    refetchRef.current = refetch
    isRelevantRef.current = isRelevant
  }, [refetch, isRelevant])

  const schedule = useCallback(() => {
    if (timerRef.current) return
    const delay = Math.max(debounceMs, lastRunRef.current + MIN_GAP_MS - Date.now())
    timerRef.current = setTimeout(() => {
      timerRef.current = null
      lastRunRef.current = Date.now()
      void (async () => {
        await refetchRef.current()
      })().catch(() => {
        // The owning hook exposes fetch errors through its own error state.
      })
    }, delay)
  }, [debounceMs])

  useEffect(() => {
    if (!lastMessage || !typesKey.split(',').includes(lastMessage.type)) return
    if (isRelevantRef.current && !isRelevantRef.current(lastMessage)) return
    schedule()
  }, [lastMessage, typesKey, schedule])

  useEffect(() => {
    if (connected && wasConnectedRef.current === false) schedule()
    // false only once a connection was lost, not before the first one.
    if (connected) wasConnectedRef.current = true
    else if (wasConnectedRef.current) wasConnectedRef.current = false
  }, [connected, schedule])

  useEffect(() => () => {
    if (timerRef.current) clearTimeout(timerRef.current)
    timerRef.current = null
  }, [typesKey])
}
