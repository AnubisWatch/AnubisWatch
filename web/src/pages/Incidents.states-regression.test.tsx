import { act, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Incidents } from './Incidents'

const mocks = vi.hoisted(() => ({ get: vi.fn(), live: () => {} }))
vi.mock('../api/client', () => ({ api: { get: mocks.get } }))
vi.mock('../hooks/useRealtimeRefresh', () => ({ useRealtimeRefresh: (_: string[], refresh: () => void) => { mocks.live = refresh } }))
const incident = (id: string) => ({ id, soul_id: id, soul_name: id, rule_id: 'r', status: 'open', severity: 'critical', started_at: new Date().toISOString(), escalation_level: 0 })
const counter = () => screen.getByText('Open', { selector: 'p' }).parentElement
const answers = (...list: Array<() => Promise<unknown>>) => mocks.get.mockImplementation((path: string) => path.startsWith('/rules') ? Promise.resolve({ data: [] }) : list.shift()!())
const show = () => render(<MemoryRouter><Incidents /></MemoryRouter>)
beforeEach(() => { mocks.get.mockReset() })

it('counts nothing while loading', () => {
  answers(() => new Promise(() => {}))
  show()
  expect(counter()).toHaveTextContent('Open—')
})

it('counts nothing after an error', async () => {
  answers(() => Promise.reject(new Error('offline')))
  show()
  await act(async () => {})
  expect(screen.getByRole('alert')).toHaveTextContent('offline')
  expect(counter()).toHaveTextContent('Open—')
  expect(screen.queryByText('No incidents found')).toBeNull()
})

it('counts loaded incidents and names its filters', async () => {
  answers(async () => [incident('a')])
  show()
  await act(async () => {})
  expect(counter()).toHaveTextContent('Open1')
  expect(screen.getByRole('textbox', { name: 'Search incidents' })).toBeInTheDocument()
  expect(screen.getByRole('combobox', { name: 'Status' })).toBeInTheDocument()
  expect(screen.getByRole('combobox', { name: 'Severity' })).toBeInTheDocument()
})

it('ignores an older answer that arrives last', async () => {
  let old!: (value: unknown) => void
  answers(() => new Promise((resolve) => { old = resolve }), async () => [incident('new')])
  show()
  await act(async () => mocks.live())
  expect(screen.getByRole('link', { name: 'new' })).toBeInTheDocument()
  await act(async () => old([]))
  expect(screen.getByRole('link', { name: 'new' })).toBeInTheDocument()
})
