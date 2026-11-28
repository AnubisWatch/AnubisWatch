import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HostMetricsPanel } from './HostMetricsPanel'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../api/client', () => ({ api }))

const t0 = 1_700_000_000
const pts = (...v: number[]) => v.map((avg, i) => ({ t: t0 + i * 60, avg, max: avg + 5 }))

const metrics = {
  soul_id: 'h1',
  from: '2026-11-29T00:00:00Z',
  to: '2026-11-29T01:00:00Z',
  step_seconds: 30,
  samples: 3,
  cpu: pts(10, 20, 30),
  memory: pts(40, 41, 42),
  swap: pts(1, 1, 1),
  load1: pts(0.5, 0.6, 0.7),
  disks: [
    { mount: '/', points: pts(55, 55, 56) },
    { mount: '/data', points: pts(90, 91, 92) },
  ],
}

describe('HostMetricsPanel', () => {
  beforeEach(() => vi.clearAllMocks())
  afterEach(cleanup)

  it('loads the default range and draws the four charts with their latest values', async () => {
    api.get.mockResolvedValue(metrics)
    render(<HostMetricsPanel soulId="h1" />)

    expect(await screen.findByTestId('host-chart-cpu')).toHaveTextContent('30.0%')
    expect(api.get).toHaveBeenCalledWith('/souls/h1/metrics?range=24h')
    expect(screen.getByTestId('host-chart-memory')).toHaveTextContent('42.0%')
    // The disk headline is the fullest mount, not the first one.
    expect(screen.getByTestId('host-chart-disk')).toHaveTextContent('92.0%')
    expect(screen.getByTestId('host-chart-load')).toHaveTextContent('0.7')
  })

  it('reloads when another range is picked', async () => {
    api.get.mockResolvedValue(metrics)
    render(<HostMetricsPanel soulId="h1" />)
    await screen.findByTestId('host-chart-cpu')

    fireEvent.click(screen.getByRole('button', { name: '1h' }))
    await waitFor(() => expect(api.get).toHaveBeenLastCalledWith('/souls/h1/metrics?range=1h'))
    expect(screen.getByRole('button', { name: '1h' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: '24h' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('tells the operator what to do when no sample has arrived', async () => {
    api.get.mockResolvedValue({ ...metrics, samples: 0, cpu: [], memory: [], swap: [], load1: [], disks: [] })
    render(<HostMetricsPanel soulId="h1" />)
    expect(await screen.findByTestId('host-metrics-empty')).toHaveTextContent('anubis agent')
    expect(screen.queryByTestId('host-chart-cpu')).not.toBeInTheDocument()
  })

  it('shows the error instead of stale charts when the request fails', async () => {
    api.get.mockRejectedValue(new Error('soul is not a host agent'))
    render(<HostMetricsPanel soulId="h1" />)
    expect(await screen.findByRole('alert')).toHaveTextContent('soul is not a host agent')
  })

  it('ignores a slow answer for a range the user already left', async () => {
    let releaseSlow: (v: unknown) => void = () => {}
    api.get
      .mockImplementationOnce(() => new Promise((resolve) => { releaseSlow = resolve }))
      .mockResolvedValue({ ...metrics, cpu: pts(77) })
    render(<HostMetricsPanel soulId="h1" />)
    fireEvent.click(screen.getByRole('button', { name: '6h' }))
    expect(await screen.findByTestId('host-chart-cpu')).toHaveTextContent('77.0%')

    releaseSlow({ ...metrics, cpu: pts(11) })
    await Promise.resolve()
    expect(screen.getByTestId('host-chart-cpu')).toHaveTextContent('77.0%')
  })
})
