import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Alerts } from './Alerts'

const mocks = vi.hoisted(() => ({ get: vi.fn(), create: vi.fn(), update: vi.fn(), rules: [] as unknown[] }))
vi.mock('../api/client', async () => ({ ...(await vi.importActual<object>('../api/client')), api: { get: mocks.get } }))
vi.mock('../api/hooks', () => ({
  useAuth: () => ({ user: null }),
  useChannels: () => ({ channels: [{ id: 'c', name: 'Ops', type: 'webhook', enabled: true, config: {} }], loading: false, refetch: vi.fn() }),
  useRules: () => ({ rules: mocks.rules, loading: false, createRule: mocks.create, updateRule: mocks.update, refetch: vi.fn() }),
  useIncidents: () => ({ incidents: [], loading: false, refetch: vi.fn() }),
}))

const rule = (scope: object) => ({ id: 'r', name: 'Shop down', enabled: true, severity: 'critical', condition: 'downtime', threshold: 0, consecutive: 2, duration: 60, channels: ['c'], scope })
beforeEach(() => {
  vi.clearAllMocks()
  mocks.get.mockImplementation((path: string) => path.startsWith('/journeys')
    ? Promise.resolve([{ id: 'j', name: 'Checkout' }])
    : Promise.resolve({ data: [{ id: 's1', name: 'Shop', type: 'http', tags: ['prod'] }, { id: 's2', name: 'Blog', type: 'http' }], pagination: { has_more: false } }))
})

const dialog = () => within(screen.getByRole('dialog'))
const add = async (name = 'New') => {
  mocks.rules = []
  render(<MemoryRouter><Alerts /></MemoryRouter>)
  fireEvent.click(screen.getByRole('button', { name: 'Add Rule' }))
  fireEvent.change(dialog().getByLabelText('Name'), { target: { value: name } })
}
const edit = async (scope: object) => {
  mocks.rules = [rule(scope)]
  render(<MemoryRouter><Alerts /></MemoryRouter>)
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: /edit.*Shop down/i })) })
}
const appliesTo = (value: string) => act(async () => { fireEvent.change(dialog().getByLabelText('Applies to'), { target: { value } }) })
const save = (name: string) => act(async () => { fireEvent.click(dialog().getByRole('button', { name })) })
const sent = () => mocks.update.mock.calls[0][1].scope

it('creates a rule for chosen monitors and journeys', async () => {
  await add()
  await appliesTo('specific')
  fireEvent.click(dialog().getByRole('checkbox', { name: /Shop/ }))
  fireEvent.click(dialog().getByRole('checkbox', { name: /Checkout/ }))
  await save('Add Rule')
  expect(mocks.create.mock.calls[0][0].scope).toMatchObject({ type: 'specific', soul_ids: ['s1', 'j'] })
})

it('creates a rule for tags and for types', async () => {
  await add()
  await appliesTo('tag')
  fireEvent.change(dialog().getByLabelText('Tags'), { target: { value: 'prod, web shop,' } })
  expect(dialog().getByLabelText('Tags')).toHaveValue('prod, web shop,')
  await save('Add Rule')
  expect(mocks.create.mock.calls[0][0].scope).toMatchObject({ type: 'tag', tags: ['prod', 'web shop'] })
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Add Rule' })) })
  expect(dialog().getByLabelText('Applies to')).toHaveValue('all')
  fireEvent.change(dialog().getByLabelText('Name'), { target: { value: 'DNS' } })
  await appliesTo('type')
  fireEvent.click(dialog().getByRole('checkbox', { name: 'DNS' }))
  await save('Add Rule')
  expect(mocks.create.mock.calls[1][0].scope).toMatchObject({ type: 'type', soul_types: ['dns'] })
})

it('does not save a scope that covers nothing', async () => {
  await add()
  await appliesTo('specific')
  await save('Add Rule')
  expect(mocks.create).not.toHaveBeenCalled()
  expect(dialog().getByText('Select at least one monitor.')).toBeInTheDocument()
})

it('shows the stored monitors, a deleted one too, and saves a change', async () => {
  await edit({ type: 'specific', soul_ids: ['s1', 'gone'], workspaces: ['w'] })
  expect(dialog().getByLabelText('Applies to')).toHaveValue('specific')
  expect(dialog().getByRole('checkbox', { name: /Shop/ })).toBeChecked()
  expect(dialog().getByRole('checkbox', { name: /Blog/ })).not.toBeChecked()
  fireEvent.click(dialog().getByRole('checkbox', { name: /gone/ }))
  await save('Save Rule')
  expect(sent()).toMatchObject({ type: 'specific', soul_ids: ['s1'], workspaces: ['w'] })
})

it('reads a scope without a type as the server does', async () => {
  await edit({ tags: ['prod'] })
  expect(dialog().getByLabelText('Applies to')).toHaveValue('tag')
  expect(dialog().getByLabelText('Tags')).toHaveValue('prod')
})

it('keeps the stored scope through an edit of something else', async () => {
  const scope = { type: 'type', soul_types: ['dns'], workspaces: ['w'] }
  await edit(scope)
  fireEvent.change(dialog().getByLabelText('Name'), { target: { value: 'Renamed' } })
  await save('Save Rule')
  expect(sent()).toEqual(scope)
})

it('says when the monitors cannot be loaded, and keeps the choice', async () => {
  mocks.get.mockImplementation(() => Promise.reject(new Error('offline')))
  const scope = { type: 'specific', soul_ids: ['s1'] }
  await edit(scope)
  expect(dialog().getByRole('alert')).toHaveTextContent('The list of monitors could not be loaded.')
  await save('Save Rule')
  expect(sent()).toEqual(scope)
})
