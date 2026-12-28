import { act, fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { Maintenance } from './Maintenance'

const state = vi.hoisted(() => ({ souls: {} as object, create: vi.fn() }))
const win = { id: 'w', name: 'Upgrade', start_time: '2026-12-01T00:00:00Z', end_time: '2026-12-01T01:00:00Z', enabled: true, soul_ids: ['s1', 'gone'] }
vi.mock('../api/hooks', async () => ({
  ...(await vi.importActual<object>('../api/hooks')),
  useSouls: () => state.souls,
}))
vi.mock('../api/client', async () => ({
  ...(await vi.importActual<object>('../api/client')),
  api: { get: vi.fn(() => Promise.resolve([win])), post: state.create, put: vi.fn(), delete: vi.fn() },
}))
const show = async () => { render(<Maintenance />); await act(async () => {}) }

beforeEach(() => { state.create.mockReset(); state.souls = { souls: [{ id: 's1', name: 'Shop' }], loading: false, error: null } })

it.each([['loading', { souls: [], loading: true, error: null }], ['not readable', { souls: [], loading: false, error: 'offline' }]])(
  'does not call services deleted while the monitors are %s', async (_, souls) => {
    state.souls = souls
    await show()
    expect(screen.getByText('Upgrade')).toBeInTheDocument()
    expect(screen.queryByText(/Deleted service/)).toBeNull()
  })

it('names services, and the deleted one once the monitors are known', async () => {
  await show()
  expect(screen.getByText('Services: Shop, Deleted service')).toBeInTheDocument()
})

it('does not close a form opened after a slow save was left', async () => {
  let done: (value: unknown) => void = () => {}
  state.create.mockReturnValue(new Promise((resolve) => { done = resolve }))
  await show()
  const open = (name: string) => {
    fireEvent.click(screen.getByRole('button', { name: 'Add Window' }))
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: name } })
    fireEvent.click(screen.getByLabelText(/All services/i))
  }
  open('First')
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: /^(Create|Create Window|Save.*)$/ })) })
  expect(state.create).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  open('Second')
  await act(async () => { done({}) })
  expect(screen.getByLabelText('Name')).toHaveValue('Second')
})
