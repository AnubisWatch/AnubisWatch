import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { StatusPages } from './StatusPages'

const mocks = vi.hoisted(() => ({ create: vi.fn(), update: vi.fn(), pages: [] as object[], souls: [] as object[] }))
vi.mock('../api/hooks', () => ({
  useStatusPages: () => ({ pages: mocks.pages, loading: false, createPage: mocks.create, updatePage: mocks.update, deletePage: vi.fn(), refetch: vi.fn() }),
  useSouls: () => ({ souls: mocks.souls }),
}))
beforeEach(() => { mocks.create.mockReset().mockResolvedValue({}); mocks.update.mockReset().mockResolvedValue({}); mocks.pages = []; mocks.souls = [] })
afterEach(cleanup)

const type = (label: string, text: string) => {
  for (let i = 1; i <= text.length; i++) fireEvent.change(screen.getByLabelText(label), { target: { value: text.slice(0, i) } })
}

it('suggests an address from the whole name, not from its first letter', () => {
  render(<StatusPages />)
  fireEvent.click(screen.getByRole('button', { name: 'Create Page' }))
  type('Name', 'Acme Status')
  expect(screen.getByLabelText('Address')).toHaveValue('acme-status')
  type('Name', 'Ödeme Sayfası!')
  expect(screen.getByLabelText('Address')).toHaveValue('odeme-sayfasi')
  fireEvent.change(screen.getByLabelText('Address'), { target: { value: 'mine' } })
  type('Name', 'Other')
  expect(screen.getByLabelText('Address')).toHaveValue('mine')
})

it('keeps the address of an existing page when its name changes', () => {
  mocks.pages = [{ id: 'p1', name: 'Acme', slug: 'acme', enabled: true, visibility: 'private', souls: [] }]
  render(<StatusPages />)
  expect(screen.getByText('Private')).toBeInTheDocument()
  fireEvent.click(screen.getByLabelText('Edit status page Acme'))
  type('Name', 'Renamed')
  expect(screen.getByLabelText('Address')).toHaveValue('acme')
})

it('says why a page could not be saved', async () => {
  mocks.create.mockRejectedValue(new Error('status page slug already in use'))
  render(<StatusPages />)
  fireEvent.click(screen.getByRole('button', { name: 'Create Page' }))
  type('Name', 'Acme')
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Create Status Page' })) })
  expect(screen.getByRole('alert')).toHaveTextContent('status page slug already in use')
})

it('can take a page offline', async () => {
  mocks.pages = [{ id: 'p1', name: 'Acme', slug: 'acme', enabled: true, souls: [] }]
  render(<StatusPages />)
  fireEvent.click(screen.getByLabelText('Edit status page Acme'))
  fireEvent.click(screen.getByRole('checkbox', { name: /visitors can open the page/ }))
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Save Status Page' })) })
  expect(mocks.update).toHaveBeenCalledWith('p1', expect.objectContaining({ enabled: false }))
})

it('shows a service under maintenance as such, not as degraded', () => {
  mocks.pages = [{ id: 'p1', name: 'Acme', slug: 'acme', enabled: true, souls: ['s1'] }]
  mocks.souls = [{ id: 's1', name: 'API', enabled: true, status: 'maintenance' }]
  render(<StatusPages />)
  expect(screen.getByText('Under maintenance')).toBeInTheDocument()
})
