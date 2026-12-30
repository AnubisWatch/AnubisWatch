import { act, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { WidgetConfig } from '../../api/client'
import { BarChartWidget } from './BarChartWidget'
import { GaugeWidget } from './GaugeWidget'
import { LineChartWidget } from './LineChartWidget'
import { StatWidget } from './StatWidget'
import { TableWidget } from './TableWidget'

const state = vi.hoisted(() => ({ post: vi.fn() }))
vi.mock('../../api/client', () => ({ api: { post: state.post } }))
vi.mock('recharts', () => {
  const chart = ({ data, children }: { data: object[]; children: ReactNode }) => <div data-testid="chart">{JSON.stringify(data)}{children}</div>
  const axis = ({ tickFormatter }: { tickFormatter?: (v: unknown) => string }) => <i>{tickFormatter?.('2026-01-02T10:00:00Z')}</i>
  const tooltip = ({ labelFormatter, formatter }: { labelFormatter?: (v: unknown) => string; formatter?: (v: unknown) => string[] }) =>
    <b>{labelFormatter?.('2026-01-02T10:00:00Z')} {formatter?.(12.5).join(' ')}</b>
  const none = () => null
  const series = ({ dataKey, children }: { dataKey: string; children?: ReactNode }) => <span data-testid={`series-${dataKey}`}>{children}</span>
  return {
    ResponsiveContainer: ({ children }: { children: ReactNode }) => children,
    AreaChart: chart, BarChart: chart, Area: series, Bar: series, Cell: none,
    XAxis: axis, YAxis: axis, CartesianGrid: none, Tooltip: tooltip,
  }
})

const widget = (type: WidgetConfig['type'], source: WidgetConfig['query']['source'], metric: string, extra: Partial<WidgetConfig> = {}): WidgetConfig => ({
  id: 'w', title: 'Mine', type, grid: { x: 0, y: 0, width: 3, height: 2 }, query: { source, metric, time_range: '24h' }, ...extra,
})
const point = (count: number) => ({ time: '2026-01-02T10:00:00Z', count, passed: count, failed: 0, avg_latency: count ? 12 : null, uptime: count ? 100 : null })

async function show(node: ReactNode) {
  let view!: ReturnType<typeof render>
  await act(async () => { view = render(<MemoryRouter>{node}</MemoryRouter>) })
  return view
}
function deferred() {
  let resolve!: (value: unknown) => void
  let reject!: (error: Error) => void
  const promise = new Promise((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
beforeEach(() => { state.post.mockReset() })

describe('every widget', () => {
  const all = { StatWidget, GaugeWidget, LineChartWidget, BarChartWidget, TableWidget }
  it.each(Object.entries(all))('%s says that loading failed instead of showing a number', async (_, View) => {
    state.post.mockRejectedValue(new Error('server is down'))
    await show(<View widget={widget('gauge', 'stats', 'uptime')} dashboardId="A" />)
    expect(screen.getByRole('alert')).toHaveTextContent('server is down')
    expect(screen.queryByText(/%/)).not.toBeInTheDocument()
  })
  it('a rejection without a message is still an error', async () => {
    state.post.mockRejectedValue('bad')
    await show(<StatWidget widget={widget('stat', 'souls', 'count')} dashboardId="A" />)
    expect(screen.getByRole('alert')).toHaveTextContent('Failed to load')
  })
})

describe('StatWidget', () => {
  it.each([
    ['uptime', 99.95, '99.95%', true],
    ['latency', 12.34, '12.3 ms', true],
    ['dead', 0, '0', false],
    ['uptime', null, '—', true],
  ])('shows %s %s as %s', async (metric, value, text, period) => {
    state.post.mockResolvedValue({ total: 7, [metric]: value })
    await show(<StatWidget widget={widget('stat', 'stats', metric)} dashboardId="A" />)
    expect(screen.getByText(text)).toBeInTheDocument()
    expect(screen.queryByText('Last 24 hours') !== null).toBe(period)
  })
  it('asks for the total when an old widget named a time series', async () => {
    state.post.mockResolvedValue({ checks: 1380 })
    await show(<StatWidget widget={widget('stat', 'judgments', 'count')} dashboardId="A" />)
    expect(state.post.mock.calls[0][0]).toMatch(/^\/dashboards\/A\/query\?tz_offset_minutes=-?\d+$/)
    expect(state.post.mock.calls[0][1]).toMatchObject({ source: 'stats', metric: 'checks' })
    expect(screen.getByText((1380).toLocaleString())).toBeInTheDocument()
  })
})

describe('GaugeWidget', () => {
  it.each([[0, '0%', null], [97, '97%', '#f59e0b'], [99.5, '99.5%', '#10b981'], [50, '50%', '#f43f5e']])('draws %s', async (value, text, color) => {
    state.post.mockResolvedValue({ uptime: value })
    const { container } = await show(<GaugeWidget widget={widget('gauge', 'stats', 'uptime')} dashboardId="A" />)
    expect(screen.getByRole('img')).toHaveAccessibleName(`Mine: ${text}`)
    expect(container.querySelectorAll('path')[1]?.getAttribute('stroke') ?? null).toBe(color)
  })
  it('without checks there is no uptime, not 0%', async () => {
    state.post.mockResolvedValue({ uptime: null })
    await show(<GaugeWidget widget={widget('gauge', 'stats', 'uptime')} dashboardId="A" />)
    expect(screen.getByText('No data in this period')).toBeInTheDocument()
  })
  it('uses stored thresholds, and shows other measures as a number', async () => {
    state.post.mockResolvedValue({ uptime: 80, count: 3 })
    const thresholds = [{ value: 10, op: 'lt', color: 'red' }, { value: 70, op: 'gt', color: 'blue' }]
    const { container } = await show(<GaugeWidget widget={widget('gauge', 'stats', 'uptime', { thresholds })} dashboardId="A" />)
    expect(container.querySelectorAll('path')[1]).toHaveAttribute('stroke', 'blue')
    await show(<GaugeWidget widget={widget('gauge', 'alerts', 'count')} dashboardId="A" />)
    expect(screen.getByText('3')).toBeInTheDocument()
  })
})

describe('charts', () => {
  it.each([['latency', 'avg_latency', '12.5 ms Response time'], ['uptime', 'uptime', '12.5% Uptime'], ['count', 'count', '12.5 Checks']])('line of %s', async (metric, key, tip) => {
    state.post.mockResolvedValue([point(0), point(4)])
    await show(<LineChartWidget widget={widget('line_chart', 'judgments', metric)} dashboardId="A" />)
    expect(screen.getByTestId(`series-${key}`)).toBeInTheDocument()
    expect(screen.getByText(tip, { exact: false })).toBeInTheDocument()
  })
  it('a period without checks is empty', async () => {
    state.post.mockResolvedValue([point(0), point(0)])
    await show(<LineChartWidget widget={widget('line_chart', 'judgments', 'latency')} dashboardId="A" />)
    await show(<BarChartWidget widget={widget('bar_chart', 'judgments', 'count')} dashboardId="A" />)
    expect(screen.getAllByText('No data in this period')).toHaveLength(2)
  })
  it('an answer that is no series draws nothing', async () => {
    state.post.mockResolvedValue({ count: 3 })
    await show(<LineChartWidget widget={widget('line_chart', 'souls', 'count')} dashboardId="A" />)
    expect(screen.getByText('No data in this period')).toBeInTheDocument()
  })
  it('bars show passed and failed checks', async () => {
    state.post.mockResolvedValue([point(4)])
    await show(<BarChartWidget widget={widget('bar_chart', 'judgments', 'count')} dashboardId="A" />)
    expect(screen.getByTestId('series-passed')).toBeInTheDocument()
    expect(screen.getByTestId('series-failed')).toBeInTheDocument()
  })
  it('bars name the statuses', async () => {
    state.post.mockResolvedValue({ healthy: 2, unhealthy: 1, other: 1, note: 'x' })
    await show(<BarChartWidget widget={widget('bar_chart', 'souls', 'status_distribution')} dashboardId="A" />)
    expect(screen.getByTestId('chart')).toHaveTextContent('"name":"Up","color":"#10b981","value":2')
    expect(screen.getByTestId('chart')).toHaveTextContent('"name":"other"')
    expect(screen.getByTestId('chart')).not.toHaveTextContent('note')
  })
})

describe('TableWidget', () => {
  const monitor = (id: string, status: string, latency_ms = 0, target = '') => ({ id, name: `Mon ${id}`, status, type: 'http', target, latency_ms })
  it('lists problems first, with links', async () => {
    state.post.mockResolvedValue([monitor('b', 'healthy', 20, 'https://b'), monitor('a', 'healthy'), monitor('c', 'unhealthy'), monitor('d', 'unknown')])
    await show(<TableWidget widget={widget('table', 'souls', 'list')} dashboardId="A" />)
    expect(screen.getAllByRole('link').map((l) => l.textContent)).toEqual(['Mon c', 'Mon d', 'Mon a', 'Mon b'])
    expect(screen.getByRole('link', { name: 'Mon c' })).toHaveAttribute('href', '/souls/c')
    expect(screen.getByText('20 ms')).toBeInTheDocument()
    expect(screen.getByText('Not checked')).toBeInTheDocument()
  })
  it('explains an empty list and a query that is no list', async () => {
    state.post.mockResolvedValueOnce([]).mockResolvedValueOnce({ count: 3 })
    await show(<TableWidget widget={widget('table', 'souls', 'list')} dashboardId="A" />)
    expect(screen.getByText('No monitors yet')).toBeInTheDocument()
    await show(<TableWidget widget={widget('table', 'souls', 'count')} dashboardId="A" />)
    expect(screen.getByText(/A table shows the list of monitors/)).toBeInTheDocument()
  })
})

describe('loading', () => {
  const stat = (metric: string, id = 'A', key = 0) => <MemoryRouter><StatWidget widget={widget('stat', 'stats', metric)} dashboardId={id} refreshKey={key} /></MemoryRouter>
  it.each([['another query', 'dead', 'A'], ['another dashboard', 'total', 'B']])('%s clears the old number at once', async (_, metric, id) => {
    const next = deferred()
    state.post.mockResolvedValueOnce({ total: 99 }).mockReturnValueOnce(next.promise)
    let view!: ReturnType<typeof render>
    await act(async () => { view = render(stat('total')) })
    view.rerender(stat(metric, id))
    expect(screen.getByRole('status')).toBeInTheDocument()
    expect(screen.queryByText('99')).not.toBeInTheDocument()
    await act(async () => { next.reject(new Error('no')) })
    expect(screen.getByRole('alert')).toBeInTheDocument()
  })
  it('a refresh keeps the number until the new one is there, and drops it on failure', async () => {
    const next = deferred()
    state.post.mockResolvedValueOnce({ total: 99 }).mockReturnValueOnce(next.promise).mockRejectedValueOnce(new Error('gone'))
    let view!: ReturnType<typeof render>
    await act(async () => { view = render(stat('total')) })
    view.rerender(stat('total', 'A', 1))
    expect(screen.getByText('99')).toBeInTheDocument()
    await act(async () => { next.resolve({ total: 100 }) })
    expect(screen.getByText('100')).toBeInTheDocument()
    await act(async () => { view.rerender(stat('total', 'A', 2)) })
    expect(screen.queryByText('100')).not.toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('gone')
  })
  it('a late answer to an older query changes nothing', async () => {
    const old = deferred()
    state.post.mockReturnValueOnce(old.promise).mockResolvedValueOnce({ dead: 2 })
    const view = render(stat('total'))
    await act(async () => { view.rerender(stat('dead')) })
    await act(async () => { old.resolve({ total: 99, dead: 99 }) })
    expect(screen.getByText('2')).toBeInTheDocument()
  })
})
