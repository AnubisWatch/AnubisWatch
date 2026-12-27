import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { Alerts } from './Alerts'

const state = vi.hoisted(() => ({ channels: [] as unknown[], refetch: vi.fn() }))
vi.mock('../api/hooks', () => ({ useAuth: () => ({ user: null }),
  useChannels: () => ({ channels: state.channels, loading: false, error: null, refetch: state.refetch }),
  useRules: () => ({ rules: [], loading: false, error: null, refetch: vi.fn() }),
  useIncidents: () => ({ incidents: [], loading: false, error: null, refetch: vi.fn() }),
}))

const channel = (name: string, extra: object = {}) => ({ id: name, name, type: 'webhook', enabled: true, config: {}, ...extra })
const delivery = { pending: 3, failing_since: '2026-12-26T12:00:00Z', last_error: 'connection refused' }

beforeEach(() => { vi.useFakeTimers(); state.refetch.mockReset() })
afterEach(() => { vi.useRealTimers() })

it('says which channel accepts nothing, since when and why, and follows it', () => {
  state.channels = [channel('Ops', { delivery }), channel('Mail')]
  render(<MemoryRouter><Alerts /></MemoryRouter>)
  expect(screen.getByRole('alert')).toHaveTextContent('Channel Ops does not accept notifications.')
  fireEvent.click(screen.getByRole('button', { name: 'Show channel' }))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(screen.getByText(/Not accepted since .*: connection refused/)).toBeInTheDocument()
  expect(screen.getByText(/3 notifications waiting/)).toBeInTheDocument()
  expect(screen.getAllByText('Not delivering')).toHaveLength(1)
  act(() => { vi.advanceTimersByTime(30_000) })
  expect(state.refetch).toHaveBeenCalledTimes(1)
})

it('counts several failing channels', () => {
  state.channels = [channel('Ops', { delivery }), channel('Mail', { delivery: { ...delivery, pending: 1 } })]
  render(<MemoryRouter><Alerts /></MemoryRouter>)
  expect(screen.getByRole('alert')).toHaveTextContent('2 channels do not accept notifications.')
  fireEvent.click(screen.getByRole('button', { name: 'Show channels' }))
  expect(screen.getByText(/1 notification waiting/)).toBeInTheDocument()
})

it('stays quiet when channels work, only have a queue, or are disabled', () => {
  state.channels = [channel('Ops'), channel('Mail', { delivery: { pending: 1 } }), channel('Old', { enabled: false, delivery })]
  render(<MemoryRouter><Alerts /></MemoryRouter>)
  expect(screen.queryByRole('alert')).toBeNull()
  act(() => { vi.advanceTimersByTime(60_000) })
  expect(state.refetch).not.toHaveBeenCalled()
})
