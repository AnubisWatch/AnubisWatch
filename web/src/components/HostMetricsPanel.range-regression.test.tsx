import { act, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { HostMetricsPanel } from './HostMetricsPanel'
import { setDisplayTimeZone } from '../utils/date'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../api/client', () => ({ api }))
vi.mock('recharts', () => {
  const Box = ({ children }: { children?: ReactNode }) => <div>{children}</div>
  return {
    CartesianGrid: () => null, Line: () => null, YAxis: () => null, LineChart: Box, ResponsiveContainer: Box,
    XAxis: ({ tickFormatter }: { tickFormatter: (t: number) => string }) => <i data-testid="tick">{tickFormatter(1_700_000_000)}</i>,
    Tooltip: ({ labelFormatter }: { labelFormatter: (t: number) => string }) => <i data-testid="tip">{labelFormatter(1_700_000_000)}</i>,
  }
})
const points = [{ t: 1_700_000_000, avg: 10, max: 12 }]
const metrics = { samples: 1, cpu: points, memory: points, swap: [], load1: points, disks: [] }
beforeEach(() => { api.get.mockReset().mockResolvedValue(metrics) })
afterEach(() => act(() => setDisplayTimeZone('')))
const pick = (range: string) => act(async () => { fireEvent.click(screen.getByRole('button', { name: range })) })

it('shows the times in the time zone chosen in Settings', async () => {
  const at = (options: object) => new Date(1_700_000_000_000).toLocaleString(undefined, { timeZone: 'Asia/Tokyo', ...options })
  setDisplayTimeZone('Asia/Tokyo')
  render(<HostMetricsPanel soulId="h" />)
  await act(async () => {})
  expect(screen.getAllByTestId('tip')[0]).toHaveTextContent(at({}))
  expect(screen.getAllByTestId('tick')[0]).toHaveTextContent(new Date(1_700_000_000_000).toLocaleTimeString(undefined, { timeZone: 'Asia/Tokyo', hour: '2-digit', minute: '2-digit' }))
})

it('says that it is loading, and shows no charts of another range', async () => {
  let finish!: (value: unknown) => void
  api.get.mockReturnValueOnce(new Promise((resolve) => { finish = resolve }))
  render(<HostMetricsPanel soulId="h" />)
  expect(screen.getByRole('status')).toHaveTextContent('Loading…')
  await act(async () => finish(metrics))
  expect(screen.getByTestId('host-chart-cpu')).toBeInTheDocument()
  expect(screen.queryByRole('status')).toBeNull()

  api.get.mockReturnValue(new Promise(() => {}))
  await pick('1h')
  expect(screen.queryByTestId('host-chart-cpu')).toBeNull()
})

it('shows no charts of another range beside an error', async () => {
  render(<HostMetricsPanel soulId="h" />)
  await act(async () => {})
  api.get.mockImplementation(() => Promise.reject(new Error('offline')))
  await pick('7d')
  expect(screen.getByRole('alert')).toHaveTextContent('offline')
  expect(screen.queryByTestId('host-chart-cpu')).toBeNull()
})
