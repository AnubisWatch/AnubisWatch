import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { Maintenance } from './Maintenance'

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }))
vi.mock('../api/client', () => ({ api: { ...mocks } }))
vi.mock('../api/hooks', () => ({ useSouls: () => ({ souls: [{ id: 's1', name: 'API', type: 'http' }] }) }))
beforeEach(() => vi.setSystemTime(new Date('2030-01-05T10:30:00Z')))
afterEach(() => { cleanup(); vi.useRealTimers() })

const past = { id: 'w', name: 'Nightly', description: '', soul_ids: ['s1'], start_time: '2030-01-01T10:00:00Z', end_time: '2030-01-01T11:00:00Z', recurring: 'daily', enabled: true, active: true }
const state = () => screen.getByRole('heading', { name: 'Nightly' }).nextElementSibling?.textContent

it.each([
  ['a later occurrence in force', {}, 'Active'],
  ['between occurrences', { active: false }, 'Scheduled'],
  ['a one-time window that is over', { active: false, recurring: '' }, 'Ended'],
  ['a disabled window', { active: false, enabled: false }, 'Disabled'],
])('shows the state of %s', async (_name, change, expected) => {
  mocks.get.mockResolvedValue([{ ...past, ...change }])
  render(<Maintenance />)
  await screen.findByText('Services: API')
  expect(state()).toBe(expected)
  fireEvent.change(screen.getByDisplayValue('All Windows'), { target: { value: expected.toLowerCase() } })
  expect(state()).toBe(expected)
})

it('names what a window covers', async () => {
  mocks.get.mockResolvedValue([{ ...past, soul_ids: [] }, { ...past, id: 'x', soul_ids: ['gone'] }])
  render(<Maintenance />)
  expect(await screen.findByText('Services: All services')).toBeInTheDocument()
  expect(screen.getByText('Services: Deleted service')).toBeInTheDocument()
})

it('reports a failed switch and a failed delete', async () => {
  mocks.get.mockResolvedValue([past])
  mocks.put.mockRejectedValue(new Error('no leader'))
  mocks.delete.mockRejectedValue(new Error('forbidden'))
  render(<Maintenance />)
  await screen.findByText('Services: API')
  await act(async () => { fireEvent.click(screen.getByLabelText('Disable maintenance window Nightly')) })
  expect(screen.getByRole('alert')).toHaveTextContent('Could not change "Nightly": no leader')
  fireEvent.click(screen.getByLabelText('Delete maintenance window Nightly'))
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Confirm deletion of Nightly' })) })
  expect(screen.getByRole('alert')).toHaveTextContent('Could not delete the window: forbidden')
})

it('starts a new window at the next full hour', async () => {
  mocks.get.mockResolvedValue([])
  render(<Maintenance />)
  await screen.findByText('No maintenance windows')
  fireEvent.click(screen.getByRole('button', { name: /add window/i }))
  const start = new Date((screen.getByLabelText('Start Time') as HTMLInputElement).value)
  const end = new Date((screen.getByLabelText('End Time') as HTMLInputElement).value)
  expect(start.getMinutes()).toBe(0)
  expect(start.getTime()).toBeGreaterThan(Date.now())
  expect(end.getTime() - start.getTime()).toBe(3_600_000)
})
