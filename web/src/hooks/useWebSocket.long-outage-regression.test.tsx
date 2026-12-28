import { act, render } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { dispatchAuthSessionChanged } from '../api/authEvents'
import type { User } from '../api/client'
import { WebSocketProvider } from './useWebSocket'

let down = false
let opened = 0
let attempts = 0
class FakeSocket {
  static OPEN = 1
  static CONNECTING = 0
  readyState = 0
  onopen: (() => void) | null = null
  onclose: (() => void) | null = null
  constructor() {
    attempts++
    setTimeout(() => {
      if (down) return this.close()
      this.readyState = 1
      opened++
      this.onopen?.()
    }, 0)
    sockets.push(this)
  }
  send() {}
  close() { this.readyState = 3; this.onclose?.() }
}
const sockets: FakeSocket[] = []

beforeEach(() => { vi.useFakeTimers(); vi.stubGlobal('WebSocket', FakeSocket); sockets.length = 0; down = false; opened = 0; attempts = 0 })
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

async function outage(ms: number) {
  render(<WebSocketProvider><div /></WebSocketProvider>)
  act(() => dispatchAuthSessionChanged({ state: 'authenticated', user: { id: 'u' } as User }))
  await act(() => vi.advanceTimersByTimeAsync(10))
  expect(opened).toBe(1)
  down = true
  act(() => sockets[0].close())
  await act(() => vi.advanceTimersByTimeAsync(ms))
  down = false
}

it.each([['ten seconds', 10_000], ['ten minutes', 600_000]])('goes live again after the server was away for %s', async (_, ms) => {
  await outage(ms)
  await act(() => vi.advanceTimersByTimeAsync(31_000))
  expect(opened).toBe(2)
  // At most one attempt every 30 s in a long outage.
  expect(attempts).toBeLessThan(30)
})

it('stops trying after logout', async () => {
  await outage(120_000)
  down = true
  act(() => dispatchAuthSessionChanged({ state: 'anonymous' }))
  const before = attempts
  await act(() => vi.advanceTimersByTimeAsync(600_000))
  expect(attempts).toBe(before)
})
