import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Judgments } from './Judgments'

const hook = vi.hoisted(() => ({ value: {} as Record<string, unknown> }))
vi.mock('../api/hooks', () => ({ useJudgments: () => hook.value }))

const check = (id: string, over = {}) => ({ id, soul_id: 's', soul_name: 'Shop', status: 'passed', latency: 10, timestamp: new Date().toISOString(), ...over })
const show = (value: Record<string, unknown>) => {
  hook.value = { data: null, loading: false, error: null, refetch: vi.fn().mockResolvedValue([]), ...value }
  return render(<MemoryRouter><Judgments /></MemoryRouter>)
}
const card = (label: string) => screen.getByText(label, { selector: 'p' }).parentElement
beforeEach(() => vi.useRealTimers())

it('keeps the table while a live refresh runs', () => {
  show({ data: [check('1')], loading: true })
  expect(screen.getByRole('link', { name: 'Shop' })).toBeInTheDocument()
})

it('keeps the table and reports a failed refresh', () => {
  show({ data: [check('1')], error: 'no leader' })
  expect(screen.getByRole('link', { name: 'Shop' })).toBeInTheDocument()
  expect(screen.getByRole('alert')).toHaveTextContent('no leader')
})

it.each([{ loading: true }, { error: 'offline' }])('shows no invented numbers for %o', (state) => {
  show(state)
  for (const label of ['Checks', 'Passed', 'Failed', 'Success Rate', 'Avg Latency', 'P95 Latency']) expect(card(label)).toHaveTextContent(`${label}—`)
})

it('shows zero checks once that is known', () => {
  show({ data: [] })
  expect(card('Checks')).toHaveTextContent('Checks0')
  expect(card('Avg Latency')).toHaveTextContent('Avg Latency—')
})

it('does not round a failure away', () => {
  show({ data: [check('f', { status: 'failed' }), ...Array.from({ length: 499 }, (_, i) => check(String(i)))] })
  expect(card('Success Rate')).toHaveTextContent('Success Rate99.8%')
})

it('counts the chosen period in the cards', () => {
  show({ data: [check('now'), check('old', { timestamp: new Date(Date.now() - 5 * 3600_000).toISOString() })] })
  expect(card('Checks')).toHaveTextContent('Checks2')
  fireEvent.change(screen.getByRole('combobox', { name: 'Period' }), { target: { value: '1h' } })
  expect(card('Checks')).toHaveTextContent('Checks1')
})

it('lists a check whose monitor has no name, and filters by every status', () => {
  show({ data: [check('1', { soul_name: undefined, soul_id: 'gone' }), check('2', { status: 'degraded' })] })
  expect(screen.getByRole('link', { name: 'gone' })).toBeInTheDocument()
  fireEvent.change(screen.getByRole('combobox', { name: 'Status' }), { target: { value: 'degraded' } })
  expect(screen.queryByRole('link', { name: 'gone' })).toBeNull()
  expect(screen.getByRole('link', { name: 'Shop' })).toBeInTheDocument()
  expect(screen.getByRole('textbox', { name: 'Search checks' })).toBeInTheDocument()
})

it.each([['works', false], ['fails', true]])('stops the refresh button when the refresh %s', async (_, fails) => {
  vi.useFakeTimers()
  // Not a mock: Vitest would report its tracked rejection as unhandled.
  show({ data: [], refetch: () => fails ? Promise.reject(new Error('offline')) : Promise.resolve([]) })
  const button = screen.getByRole('button', { name: 'Refresh checks' })
  await act(async () => { fireEvent.click(button) })
  expect(button).toHaveClass('animate-spin')
  await act(async () => { vi.advanceTimersByTime(1000) })
  expect(button).not.toHaveClass('animate-spin')
})
