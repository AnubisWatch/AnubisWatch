import { act, render } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { WebSocketContext } from './webSocketContext'
import { useRealtimeRefresh } from './useRealtimeRefresh'

const refetch = vi.fn()
function Harness({ delay }: { delay?: number }) {
  useRealtimeRefresh(['judgment'], refetch, delay)
  return null
}
let count = 0
const tree = (delay?: number, connected = true, message = false) => (
  <WebSocketContext.Provider value={{ connected, messages: [], send: () => {}, connect: () => {}, disconnect: () => {},
    lastMessage: message ? { type: 'judgment', timestamp: String(count++) } : null }}>
    <Harness delay={delay} />
  </WebSocketContext.Provider>
)

beforeEach(() => { vi.useFakeTimers(); refetch.mockReset() })
afterEach(() => { vi.useRealTimers() })

const stream = (everyMs: number, forMs: number, delay?: number) => {
  const view = render(tree(delay))
  for (let t = 0; t < forMs; t += everyMs) {
    view.rerender(tree(delay, true, true))
    act(() => { vi.advanceTimersByTime(everyMs) })
  }
}

// 120 monitors checked every minute send two results a second.
it('refreshes while results never pause for the debounce time', () => {
  stream(500, 60_000)
  expect(refetch.mock.calls.length).toBeGreaterThanOrEqual(10)
  // Still far from one request per result.
  expect(refetch.mock.calls.length).toBeLessThanOrEqual(15)
})

it('refreshes a slow view with a result every five seconds', () => {
  stream(5000, 60_000, 10_000)
  expect(refetch.mock.calls.length).toBeGreaterThanOrEqual(4)
})

it('refreshes once after a single result', () => {
  stream(60_000, 60_000)
  expect(refetch).toHaveBeenCalledTimes(1)
})

it('catches up after the connection was lost, but not on the first connect', () => {
  const view = render(tree(undefined, false))
  view.rerender(tree(undefined, true))
  act(() => { vi.advanceTimersByTime(5000) })
  expect(refetch).not.toHaveBeenCalled()
  view.rerender(tree(undefined, false))
  view.rerender(tree(undefined, true))
  act(() => { vi.advanceTimersByTime(5000) })
  expect(refetch).toHaveBeenCalledTimes(1)
})
