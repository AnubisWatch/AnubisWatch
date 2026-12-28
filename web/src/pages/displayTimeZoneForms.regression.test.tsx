import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { customPeriod } from '../api/reports'
import { StatusPageIncidents } from '../components/StatusPageIncidents'
import { formatDateTime, setDisplayTimeZone } from '../utils/date'
import { Maintenance } from './Maintenance'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() }))
vi.mock('../api/client', () => ({ api }))
vi.mock('../api/authEvents', () => ({ AUTH_SESSION_CHANGED_EVENT: 'x', getLastKnownUser: () => ({ id: 'me', role: 'admin' }) }))

// No test runner sits in both of these zones, so at least one case differs
// from the browser's own time wherever this runs.
const zones = [
  { zone: 'Asia/Tokyo', shown: ['2030-01-01T19:00', '2030-01-01T21:00'], day: '2029-12-31T15:00:00.000Z' },
  { zone: 'America/New_York', shown: ['2030-01-01T05:00', '2030-01-01T07:00'], day: '2030-01-01T05:00:00.000Z' },
]
const start = '2030-01-01T10:00:00.000Z'
const end = '2030-01-01T12:00:00.000Z'
const maintenance = {
  id: 'w', name: 'Upgrade', description: '', workspace_id: 'default', start_time: start, end_time: end,
  recurring: '', enabled: true, tags: [], soul_ids: [],
}
const announcement = { id: 'a', title: 'Planned work', message: 'm', starts_at: start, ends_at: end, phase: 'upcoming', affected_souls: [] }

beforeEach(() => {
  vi.resetAllMocks()
  api.get.mockImplementation((path: string) => {
    if (path.startsWith('/souls')) return Promise.resolve({ data: [], pagination: { total: 0, offset: 0, limit: 100, has_more: false } })
    if (path === '/maintenance') return Promise.resolve([maintenance])
    return Promise.resolve(path.endsWith('/announcements') || path.endsWith('/maintenance') ? [announcement] : [])
  })
  api.put.mockResolvedValue({})
  api.patch.mockResolvedValue({})
})
afterEach(() => { setDisplayTimeZone('') })

// Lists showed the time zone chosen in Settings while the forms took the
// browser's: a window typed as 19:00 started at another hour.
describe.each(zones)('forms with the display time zone $zone', ({ zone, shown, day }) => {
  beforeEach(() => { setDisplayTimeZone(zone) })

  it('shows and saves a maintenance window in it', async () => {
    render(<Maintenance />)
    expect(await screen.findByText(formatDateTime(start))).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /edit/i }))
    const dialog = within(screen.getByRole('dialog'))
    expect(dialog.getByLabelText('Start Time')).toHaveValue(shown[0])
    expect(dialog.getByLabelText('End Time')).toHaveValue(shown[1])
    expect(dialog.getByText(new RegExp(zone))).toBeInTheDocument()
    await act(async () => { fireEvent.click(dialog.getByRole('button', { name: /save|update/i })) })
    expect(api.put).toHaveBeenCalledWith('/maintenance/w', expect.objectContaining({ start_time: start, end_time: end }))
  })

  it('shows and saves an announcement in it', async () => {
    render(<StatusPageIncidents page={{ id: 'p', name: 'Acme', slug: 'acme', enabled: true, souls: [] }} souls={[]} onClose={() => {}} />)
    fireEvent.click(await screen.findByRole('tab', { name: 'Maintenance' }))
    await screen.findByText('Planned work')
    fireEvent.click(screen.getByRole('button', { name: /edit/i }))
    expect(screen.getByLabelText('Starts')).toHaveValue(shown[0])
    expect(screen.getByLabelText('Ends')).toHaveValue(shown[1])
    expect(screen.getByText(new RegExp(zone))).toBeInTheDocument()
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /save|update/i })) })
    expect(api.patch).toHaveBeenCalledWith(expect.stringContaining('/announcements/a'), expect.objectContaining({ starts_at: start, ends_at: end }))
  })

  it('takes whole days of it for a report', () => {
    const period = customPeriod('2030-01-01', '2030-01-01', new Date('2031-01-01T00:00:00Z'), null)
    if (typeof period === 'string') throw new Error(period)
    expect(period.from.toISOString()).toBe(day)
    expect(period.to.getTime() - period.from.getTime()).toBe(24 * 3_600_000)
  })
})

it('uses the browser time without a chosen zone', async () => {
  render(<Maintenance />)
  await screen.findByText(formatDateTime(start))
  fireEvent.click(screen.getByRole('button', { name: /edit/i }))
  const input = within(screen.getByRole('dialog')).getByLabelText('Start Time') as HTMLInputElement
  expect(new Date(input.value).toISOString()).toBe(start)
})
