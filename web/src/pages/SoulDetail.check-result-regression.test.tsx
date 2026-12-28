import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { SoulDetail } from './SoulDetail'
import { EventsFeed } from '../components/EventsFeed'

const state = vi.hoisted(() => ({ forceCheck: vi.fn(), messages: [] as unknown[] }))
vi.mock('../api/hooks', () => ({
  useSoul: () => ({ soul: { id: 'a', name: 'a', target: 'https://x.test', type: 'http', enabled: true, tags: [] }, loading: false, error: null, forceCheck: state.forceCheck, refetch: async () => {} }),
  useSoulJudgments: () => ({ data: [], loading: false, error: null, refetch: async () => {} }),
  useSoulUptime: () => ({ data: null, loading: false, error: null, refetch: async () => {} }),
}))
vi.mock('../hooks/webSocketContext', async () => ({ ...(await vi.importActual<object>('../hooks/webSocketContext')), useWebSocket: () => ({ messages: state.messages, subscribe: () => () => {} }) }))
afterEach(cleanup)

it.each([
  ['degraded', { error: 'certificate expires in 5 days' }, 'Degraded: certificate expires in 5 days'],
  ['maintenance', {}, 'In maintenance'],
  ['passed', { latency: 8 }, 'Check passed! Latency: 8ms'],
  ['failed', { error: 'refused' }, 'Check failed: refused'],
])('names a %s check result', async (status, more, text) => {
  state.forceCheck.mockResolvedValue({ status, ...more })
  render(<MemoryRouter initialEntries={['/souls/a']}><Routes><Route path="/souls/:id" element={<SoulDetail />} /></Routes></MemoryRouter>)
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Check Now' })) })
  expect(screen.getByText(text)).toBeInTheDocument()
})

it.each([
  ['degraded', 'Health check degraded'],
  ['embalmed', 'Monitor in maintenance'],
  ['alive', 'Health check passed'],
  ['dead', 'Health check failed'],
])('names a %s event', (status, text) => {
  state.messages = [{ type: 'judgment', timestamp: new Date().toISOString(), data: { id: '1', soul_name: 'Shop', status } }]
  render(<EventsFeed />)
  expect(screen.getByText(text)).toBeInTheDocument()
})
