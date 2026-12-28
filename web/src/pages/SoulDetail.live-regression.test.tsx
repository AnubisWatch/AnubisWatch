import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { WebSocketContext, type WebSocketMessage } from '../hooks/webSocketContext'
import { SoulDetail } from './SoulDetail'

// The real API client and hooks against a server that, like the Go one,
// replaces the whole monitor on PUT and refuses one without a name.
let stored: Record<string, unknown>
let refuse = ''
const puts: Record<string, unknown>[] = []
const answer = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))

beforeEach(() => {
  vi.useFakeTimers()
  puts.length = 0
  refuse = ''
  stored = { id: 's1', workspace_id: 'default', name: 'Shop', type: 'http', target: 'https://shop.example', weight: '1m0s', timeout: '10s', enabled: true, http: { method: 'GET', valid_status: [200], body_regex: 'ok' }, status: 'healthy' }
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'PUT') {
      const body = JSON.parse(String(init.body))
      puts.push(body)
      if (refuse) return answer({ error: refuse }, 503)
      if (!body.name) return answer({ error: 'config error: name — name is required' }, 400)
      stored = { ...body, status: 'healthy' }
      return answer(stored)
    }
    if (url.endsWith('/souls/s1')) return answer(stored)
    if (url.includes('/judgments')) return answer({ data: [], pagination: { total: 0, has_more: false } })
    if (url.includes('/uptime')) return answer({ soul_id: 's1', windows: {}, series: { range: '24h', step_seconds: 3600, points: [] } })
    return answer({ locations: [] })
  }))
})
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

const page = (lastMessage: WebSocketMessage | null) => (
  <WebSocketContext.Provider value={{ connected: true, messages: [], send: () => {}, lastMessage, connect: () => {}, disconnect: () => {} }}>
    <MemoryRouter initialEntries={['/souls/s1']}>
      <Routes><Route path="/souls/:id" element={<SoulDetail />} /></Routes>
    </MemoryRouter>
  </WebSocketContext.Provider>
)
const settle = () => act(async () => { await vi.advanceTimersByTimeAsync(0) })
const judged = (soul_id: string): WebSocketMessage => ({ type: 'judgment', data: { soul_id }, timestamp: new Date().toISOString() })

it('pauses the monitor without losing its settings', async () => {
  render(page(null))
  await settle()
  fireEvent.click(screen.getByRole('button', { name: 'Pause' }))
  await settle()
  expect(puts).toHaveLength(1)
  expect(puts[0]).toMatchObject({ enabled: false, name: 'Shop', type: 'http', target: 'https://shop.example', weight: '60s', timeout: '10s', http: { body_regex: 'ok' } })
  expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
})

it('says when pausing was refused', async () => {
  refuse = 'no cluster leader'
  render(page(null))
  await settle()
  fireEvent.click(screen.getByRole('button', { name: 'Pause' }))
  await settle()
  expect(screen.getByText(/no cluster leader/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Pause' })).toBeInTheDocument()
})

it('follows new results of this monitor and keeps the page in view meanwhile', async () => {
  const view = render(page(null))
  await settle()
  expect(screen.getByText('Healthy')).toBeInTheDocument()
  stored = { ...stored, status: 'unhealthy' }

  view.rerender(page(judged('other')))
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(screen.getByText('Healthy')).toBeInTheDocument()

  view.rerender(page(judged('s1')))
  act(() => { vi.advanceTimersByTime(750) })
  expect(screen.getByRole('heading', { name: 'Shop' })).toBeInTheDocument()
  await settle()
  expect(screen.getByText('Down')).toBeInTheDocument()
})
