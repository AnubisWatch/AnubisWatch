import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Reports } from './Reports'

const mocks = vi.hoisted(() => ({ fetch: vi.fn() }))
vi.mock('../api/reports', async () => ({ ...(await vi.importActual<object>('../api/reports')), fetchSLAReport: mocks.fetch }))

const row = (checks: number) => ({ period_seconds: 1, excluded_seconds: 0, monitored_seconds: 1, no_data_seconds: 0, checks, failed: 0, availability_percent: 100, downtime_seconds: 0, incidents: 0, mttr_seconds: null })
const report = (checks: number) => ({ from: '2026-10-01T00:00:00Z', to: '2026-10-30T00:00:00Z', target_percent: 99.9, clipped: false, summary: row(checks), souls: [{ ...row(checks), soul_id: 's', soul_name: 'Shop' }] })

beforeEach(async () => {
  mocks.fetch.mockReset().mockResolvedValueOnce(report(4321))
  render(<MemoryRouter><Reports /></MemoryRouter>)
  await act(async () => {})
  expect(screen.getByRole('link', { name: 'Shop' })).toBeInTheDocument()
})

// "7 days" was pressed while the numbers of 30 days stayed below it.
it('does not show the numbers of the previous period', async () => {
  let finish!: (value: unknown) => void
  mocks.fetch.mockReturnValueOnce(new Promise((resolve) => { finish = resolve }))
  fireEvent.click(screen.getByRole('button', { name: '7 days' }))
  expect(screen.queryByRole('link', { name: 'Shop' })).toBeNull()
  expect(screen.queryByText(/4,?\.?321/)).toBeNull()
  expect(screen.getByText('Calculating…')).toBeInTheDocument()
  await act(async () => finish(report(7)))
  expect(screen.getByText('7 checks, 0 failed')).toBeInTheDocument()
})

it('does not show them after an error either', async () => {
  mocks.fetch.mockReturnValueOnce(Promise.reject(new Error('timed out')))
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '7 days' })) })
  expect(screen.getByRole('alert')).toHaveTextContent('timed out')
  expect(screen.queryByRole('link', { name: 'Shop' })).toBeNull()
})
