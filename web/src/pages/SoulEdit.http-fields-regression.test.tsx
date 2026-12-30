import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { SoulEdit } from './SoulEdit'
import { Souls } from './Souls'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('../api/client', async () => ({ ...(await vi.importActual<object>('../api/client')), api }))

const stored = {
  id: 'a', name: 'Shop', type: 'http', target: 'https://x.test', enabled: true, weight: 60, timeout: 10, tags: ['prod', 'web shop'],
  http: { method: 'GET', valid_status: [200], follow_redirects: true, headers: { 'X-Key': '[REDACTED]', 'X-Old': '[REDACTED]' }, body_contains: 'Welcome', body_regex: 'ok' },
}
beforeEach(() => {
  api.put.mockReset().mockResolvedValue({})
  api.post.mockReset().mockResolvedValue({ ...stored, id: 'n' })
  api.get.mockImplementation((path: string) => Promise.resolve(path === '/souls/a' ? stored : { data: [], pagination: { has_more: false } }))
})
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
const openEdit = async () => {
  render(<MemoryRouter initialEntries={['/souls/a/edit']}><Routes><Route path="/souls/:id/edit" element={<SoulEdit />} /><Route path="*" element={null} /></Routes></MemoryRouter>)
  await act(async () => {})
}
const save = async () => {
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Save Changes' })) })
  return api.put.mock.calls[0][1]
}

it('keeps headers, body text and tags through an edit of the name', async () => {
  await openEdit()
  type('Name', 'Shop 2')
  expect(await save()).toMatchObject({ name: 'Shop 2', tags: stored.tags, http: stored.http })
})

it('shows and changes them', async () => {
  await openEdit()
  expect(screen.getByLabelText('Header 1 name')).toHaveValue('X-Key')
  expect(screen.getByLabelText('Header 1 value')).toHaveValue('[REDACTED]')
  expect(screen.getByLabelText('Page must contain')).toHaveValue('Welcome')
  expect(screen.getByLabelText('Tags')).toHaveValue('prod, web shop')
  fireEvent.click(screen.getByRole('button', { name: 'Remove header 2' }))
  type('Page must contain', '')
  type('Tags', 'prod, new one, ')
  expect(screen.getByLabelText('Tags')).toHaveValue('prod, new one, ')
  const sent = await save()
  expect(sent.tags).toEqual(['prod', 'new one'])
  expect(sent.http.headers).toEqual({ 'X-Key': '[REDACTED]' })
  expect(sent.http.body_contains).toBeUndefined()
  expect(sent.http.body_regex).toBe('ok')
})

it('can remove the last header', async () => {
  await openEdit()
  fireEvent.click(screen.getByRole('button', { name: 'Remove header 2' }))
  fireEvent.click(screen.getByRole('button', { name: 'Remove header 1' }))
  expect((await save()).http.headers).toEqual({})
})

it('sends them with a new monitor', async () => {
  render(<MemoryRouter initialEntries={['/souls?new=1']}><Souls /></MemoryRouter>)
  await act(async () => {})
  type('Name', 'API')
  type('HTTP URL', 'https://api.test')
  type('Page must contain', '"ok"')
  type('Tags', 'prod')
  fireEvent.click(screen.getByRole('button', { name: 'Add header' }))
  type('Header 1 name', 'Authorization')
  type('Header 1 value', 'Bearer t')
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Create Monitor' })) })
  expect(api.post.mock.calls[0][1]).toMatchObject({ tags: ['prod'], http: { headers: { Authorization: 'Bearer t' }, body_contains: '"ok"' } })
})
