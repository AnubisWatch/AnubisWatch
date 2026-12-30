import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { Alerts } from './Alerts'

const hooks = vi.hoisted(() => ({ rules: {} as Record<string, unknown>, acknowledge: vi.fn(), deleteChannel: vi.fn(), updateRule: vi.fn(), deleteRule: vi.fn() }))
vi.mock('../api/hooks', () => ({
  useAuth: () => ({ user: null }),
  useChannels: () => ({ channels: [{ id: 'c', name: 'Ops', type: 'webhook', enabled: true, config: {} }], loading: false, error: null, refetch: vi.fn(), deleteChannel: hooks.deleteChannel }),
  useRules: () => ({ loading: false, error: null, refetch: vi.fn(), updateRule: hooks.updateRule, deleteRule: hooks.deleteRule, ...hooks.rules }),
  useIncidents: () => ({ incidents: [{ id: 'i', rule_id: 'r', soul_id: 's', soul_name: 'Shop', severity: 'critical', status: 'open', started_at: '2026-12-01T00:00:00Z' }], loading: false, error: null, refetch: vi.fn(), acknowledgeIncident: hooks.acknowledge }),
}))

const rule = { id: 'r', name: 'Down', condition: 'downtime', threshold: 1, severity: 'critical', enabled: true, channels: ['c'] }
const page = () => render(<MemoryRouter><Alerts /></MemoryRouter>)
const click = (name: string) => act(async () => { fireEvent.click(screen.getByRole('button', { name })) })
const refused = () => Promise.reject(new Error('no cluster leader'))

beforeEach(() => { vi.resetAllMocks(); hooks.rules = { rules: [rule] } })

describe('a refused action is reported', () => {
  it('switching a rule', async () => {
    hooks.updateRule.mockImplementation(refused)
    page()
    await act(async () => { fireEvent.click(screen.getByRole('switch', { name: 'Disable rule Down' })) })
    expect(screen.getByRole('alert')).toHaveTextContent('no cluster leader')
    // Gone once the action works.
    hooks.updateRule.mockResolvedValue({})
    await act(async () => { fireEvent.click(screen.getByRole('switch', { name: 'Disable rule Down' })) })
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('deleting a rule', async () => {
    hooks.deleteRule.mockImplementation(refused)
    page()
    await click('Delete rule')
    await click('Confirm')
    expect(screen.getByRole('alert')).toHaveTextContent('no cluster leader')
  })

  it('deleting a channel', async () => {
    hooks.deleteChannel.mockImplementation(refused)
    page()
    fireEvent.click(screen.getByRole('tab', { name: /Channels/ }))
    await click('Delete channel Ops')
    await click('Confirm')
    expect(screen.getByRole('alert')).toHaveTextContent('no cluster leader')
  })

  it('acknowledging an incident', async () => {
    hooks.acknowledge.mockImplementation(refused)
    page()
    fireEvent.click(screen.getByRole('tab', { name: /History/ }))
    await click('Acknowledge')
    expect(screen.getByRole('alert')).toHaveTextContent('no cluster leader')
  })
})

describe('an empty rule list', () => {
  const claim = () => screen.queryByText('No alert rules yet')
  it('is not claimed while loading', () => { hooks.rules = { rules: [], loading: true }; page(); expect(claim()).toBeNull() })
  it('is not claimed after a failed load', () => { hooks.rules = { rules: [], error: 'storage offline' }; page(); expect(claim()).toBeNull(); expect(screen.getByText('storage offline')).toBeInTheDocument() })
  it('is claimed when there are none', () => { hooks.rules = { rules: [] }; page(); expect(claim()).toBeInTheDocument() })
})

it('names the channel fields and starts at the first one', async () => {
  page()
  fireEvent.click(screen.getByRole('tab', { name: /Channels/ }))
  fireEvent.click(screen.getAllByRole('button', { name: /Add Channel/ })[0])
  expect(screen.getByLabelText('Name')).toHaveFocus()
  expect(screen.getByLabelText('Webhook URL')).toBeInTheDocument()
  const pick = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  pick('Email')
  expect(screen.getByRole('button', { name: 'Email' })).toHaveAttribute('aria-pressed', 'true')
  for (const field of ['SMTP Host', 'SMTP Port', 'From', 'Recipients']) expect(screen.getByLabelText(field)).toBeInTheDocument()
  pick('Slack')
  expect(screen.getByLabelText('Slack Webhook URL')).toBeInTheDocument()
  pick('Discord')
  expect(screen.getByLabelText('Discord Webhook URL')).toBeInTheDocument()
  pick('PagerDuty')
  expect(screen.getByLabelText('Integration Key')).toBeInTheDocument()
})
