import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { Alerts } from './Alerts'

const channel = { id: 'c1', name: 'Ops', type: 'webhook', enabled: true, config: {} }
const customRule = {
  id: 'r1', name: 'Recovered', enabled: true, severity: 'info', channels: ['c1'], scope: { type: 'all' }, cooldown: '5m',
  conditions: [{ type: 'status_change', from: 'dead', to: 'alive', threshold: 0 }],
}
let rules: unknown[]

const page = (data: unknown[]) => ({ data, pagination: { total: data.length, offset: 0, limit: 100, has_more: false } })
const sent = (method: string) => {
  const call = vi.mocked(fetch).mock.calls.find(([, init]) => init?.method === method)
  return call && JSON.parse(String(call[1]?.body))
}
const mount = (path = '/alerts') =>
  render(<MemoryRouter initialEntries={[path]}><Alerts /></MemoryRouter>)

// The real API client is used: the mistakes were in the conversion between the
// form's fields and the API's conditions.
describe('alert rule conditions', () => {
  beforeEach(() => {
    rules = []
    global.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), 'http://localhost').pathname
      const body = init?.method && init.method !== 'GET' ? {}
        : path.endsWith('/channels') ? page([channel]) : path.endsWith('/rules') ? page(rules) : []
      return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }) as typeof fetch
  })

  it('keeps a condition the form cannot express when the rule is switched off', async () => {
    rules = [customRule]
    mount()
    expect(await screen.findByText('Status changes from down to up')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('switch', { name: 'Disable rule Recovered' }))
    await waitFor(() => expect(sent('PUT')).toBeTruthy())
    expect(sent('PUT').conditions).toEqual(customRule.conditions)
    expect(sent('PUT').enabled).toBe(false)
  })

  it('keeps it when the rule is edited, and replaces it only when another is chosen', async () => {
    rules = [customRule]
    mount()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit rule Recovered' }))
    expect(screen.getByLabelText('Alert when')).toHaveValue('custom')
    fireEvent.click(screen.getByRole('button', { name: 'Save Rule' }))
    await waitFor(() => expect(sent('PUT')).toBeTruthy())
    expect(sent('PUT').conditions).toEqual(customRule.conditions)

    vi.mocked(fetch).mockClear()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit rule Recovered' }))
    fireEvent.change(screen.getByLabelText('Alert when'), { target: { value: 'downtime' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save Rule' }))
    await waitFor(() => expect(sent('PUT')).toBeTruthy())
    expect(sent('PUT').conditions).toEqual([expect.objectContaining({ type: 'consecutive_failures', threshold: 2 })])
  })

  // Every condition used to show Threshold (ms), Duration and Consecutive, all
  // starting from 5000: a certificate rule alerted 5000 days before expiry.
  it.each([
    ['downtime', ['Failed checks in a row'], { type: 'consecutive_failures', threshold: 2 }],
    ['response_time', ['Slower than (ms)'], { type: 'threshold', metric: 'latency_ms', operator: '>', value: 2000 }],
    ['error_rate', ['Failed checks (%)', 'Within (seconds)'], { type: 'failure_rate', threshold: 20, window: '300s' }],
    ['ssl_expiry', ['Days left'], { type: 'threshold', metric: 'tls_expiry_days', operator: '<', value: 14 }],
  ])('asks only for what %s needs', async (condition, labels, expected) => {
    mount('/alerts?new=rule')
    // Opened by link: the form is there and the enabled channel is chosen.
    await waitFor(() => expect(screen.getByRole('checkbox', { name: /Ops/ })).toBeChecked())
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Rule' } })
    fireEvent.change(screen.getByLabelText('Alert when'), { target: { value: condition } })
    const numbers = screen.getAllByRole('spinbutton')
    expect(numbers.map((input) => (input as HTMLInputElement).labels?.[0].textContent)).toEqual(labels)
    fireEvent.click(screen.getAllByRole('button', { name: 'Add Rule' }).at(-1)!)
    await waitFor(() => expect(sent('POST')).toBeTruthy())
    expect(sent('POST').conditions).toEqual([expect.objectContaining(expected)])
  })

  it("says when a rule's channel no longer exists, and drops it on edit", async () => {
    rules = [{ ...customRule, channels: ['gone', 'c1'] }]
    mount()
    expect(await screen.findByText('Deleted channel')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Edit rule Recovered' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save Rule' }))
    await waitFor(() => expect(sent('PUT')).toBeTruthy())
    expect(sent('PUT').channels).toEqual(['c1'])
  })

  it('names the rules that lose a channel before it is deleted', async () => {
    rules = [customRule]
    mount()
    await screen.findByText('Status changes from down to up')
    fireEvent.click(screen.getByRole('tab', { name: /channels/i }))
    fireEvent.click(screen.getByRole('button', { name: 'Delete channel Ops' }))
    expect(screen.getByText(/will no longer send alerts to it/)).toHaveTextContent('Recovered')
  })
})
