import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { Cluster } from './Cluster'
import { Dashboard } from './Dashboard'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../api/client', async () => ({ ...(await vi.importActual<object>('../api/client')), api }))
vi.mock('../components/EventsFeed', () => ({ EventsFeed: () => null }))
const pending = () => new Promise(() => {})
const loaded: Record<string, unknown> = {
  '/stats/overview': { judgments: { today: 12, avg_latency_ms: 5 }, souls: { total: 3 }, alerts: { sent_alerts: 2 } },
  '/cluster/status': { is_clustered: false, node_id: 'n', state: 'solo' },
  '/cluster/peers': [],
}
const answer = (path: string) => Promise.resolve(loaded[path] ?? { data: [], pagination: { has_more: false } })
const show = async (page: React.ReactElement) => {
  render(<MemoryRouter>{page}</MemoryRouter>)
  await act(async () => {})
}
const service = (name: string) => screen.getByText(name, { selector: '.space-y-3 p' }).closest('.justify-between')
beforeEach(() => { api.get.mockReset() })
afterEach(() => vi.useRealTimers())

it('does not call anything operational while the overview loads', async () => {
  api.get.mockImplementation(pending)
  await show(<Dashboard />)
  expect(screen.queryByText('Operational')).toBeNull()
  expect(screen.getByRole('heading', { name: 'System Status' }).parentElement).not.toHaveTextContent(/0 checks|0 sent|Healthy|Active/)
})

it('calls it operational once it is', async () => {
  api.get.mockImplementation(answer)
  await show(<Dashboard />)
  expect(service('Probe Engine')).toHaveTextContent('Operational12 checks')
  expect(service('Storage')).toHaveTextContent('OperationalHealthy')
  expect(service('Alerts')).toHaveTextContent('Operational2 sent')
})

it('does not know the checks of an unreachable server', async () => {
  api.get.mockImplementation(() => Promise.reject(new Error('offline')))
  await show(<Dashboard />)
  expect(service('Probe Engine')).toHaveTextContent('Unknown')
  expect(service('Alerts')).toHaveTextContent('Unknown')
  expect(service('Storage')).toHaveTextContent('DownUnavailable')
})

const summary = (label: string) => screen.getByText(label).parentElement
it('shows no zero on the cluster page before the counts are known', async () => {
  api.get.mockImplementation((path: string) => path === '/stats/overview' ? pending() : answer(path))
  await show(<Cluster />)
  expect(summary('Monitors')).toHaveTextContent('Monitors—')
  expect(summary("Today's Checks")).toHaveTextContent("Today's Checks—")
})
it('shows the counts of the cluster page', async () => {
  api.get.mockImplementation(answer)
  await show(<Cluster />)
  expect(summary('Monitors')).toHaveTextContent('Monitors3')
})

it.each([['Overview', Dashboard, 'Refresh dashboard'], ['Cluster', Cluster, 'Refresh cluster status']])('%s: a failed refresh does not spin forever', async (_, Page, name) => {
  vi.useFakeTimers()
  api.get.mockImplementation(answer)
  await show(<Page />)
  api.get.mockImplementation(() => Promise.reject(new Error('offline')))
  const button = () => screen.getByRole('button', { name })
  await act(async () => { fireEvent.click(button()) })
  expect(button()).toHaveClass('animate-spin')
  await act(async () => { vi.advanceTimersByTime(1000) })
  expect(button()).not.toHaveClass('animate-spin')
})
