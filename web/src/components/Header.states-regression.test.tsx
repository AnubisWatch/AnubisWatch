import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Header } from './Header'
import { Souls } from '../pages/Souls'

const mocks = vi.hoisted(() => ({ incidents: {} as Record<string, unknown>, get: vi.fn() }))
vi.mock('../api/hooks', async () => ({ ...(await vi.importActual<object>('../api/hooks')), useAuth: () => ({ user: null }), useIncidents: () => mocks.incidents }))
vi.mock('../api/client', async () => ({ ...(await vi.importActual<object>('../api/client')), api: { get: mocks.get } }))
vi.mock('./WorkspaceSwitcher', () => ({ WorkspaceSwitcher: () => null }))

const soul = (name: string) => ({ id: name, name, type: 'http', target: 'https://x.test', enabled: true, status: 'healthy' })
beforeEach(() => {
  mocks.incidents = { incidents: [], loading: false, error: null }
  mocks.get.mockResolvedValue({ data: [soul('shop'), soul('blog')], pagination: { has_more: false } })
})
const show = (path = '/') => render(<MemoryRouter initialEntries={[path]}><Header /><Routes><Route path="/souls" element={<Souls />} /><Route path="*" element={null} /></Routes></MemoryRouter>)

it.each([{ loading: true }, { error: 'offline' }])('does not claim there are no incidents for %o', (state) => {
  Object.assign(mocks.incidents, state)
  show()
  expect(screen.getByRole('button', { name: 'Incidents' })).toBeInTheDocument()
})

it('says so once it is known', () => {
  show()
  expect(screen.getByRole('button', { name: 'No open incidents' })).toBeInTheDocument()
})

it('searches again while the monitor list is open', async () => {
  show('/')
  const search = (text: string) => act(async () => {
    const box = screen.getByRole('searchbox', { name: 'Search monitors' })
    fireEvent.change(box, { target: { value: text } })
    fireEvent.keyDown(box, { key: 'Enter' })
  })
  await search('shop')
  expect(screen.getByText('shop')).toBeInTheDocument()
  expect(screen.queryByText('blog')).toBeNull()
  await search('blog')
  expect(screen.getByText('blog')).toBeInTheDocument()
  expect(screen.queryByText('shop')).toBeNull()
})
