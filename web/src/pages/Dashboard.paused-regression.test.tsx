import { act, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { Dashboard } from './Dashboard'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../api/client', async () => ({ ...(await vi.importActual<object>('../api/client')), api }))
vi.mock('../components/EventsFeed', () => ({ EventsFeed: () => null }))

it('counts a paused monitor as paused, not as healthy too', async () => {
  const soul = (id: string, enabled: boolean) => ({ id, name: id, type: 'http', target: 'x', enabled, status: 'healthy' })
  api.get.mockImplementation((path: string) => path.startsWith('/souls')
    ? Promise.resolve({ data: [soul('a', true), soul('b', false), soul('c', false)], pagination: { total: 3, has_more: false } })
    : Promise.reject(new Error('not needed')))
  render(<MemoryRouter><Dashboard /></MemoryRouter>)
  await act(async () => {})
  expect(screen.getByText('2 paused')).toBeInTheDocument()
  expect(screen.getByText('Responding normally').parentElement).toHaveTextContent('Healthy1Responding normally')
})
