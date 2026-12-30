import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { StatusPageIncidents } from './StatusPageIncidents'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), delete: vi.fn() }))
vi.mock('../api/client', () => ({ api }))
vi.mock('../api/authEvents', () => ({ AUTH_SESSION_CHANGED_EVENT: 'x', getLastKnownUser: () => ({ id: 'me', role: 'admin' }) }))

const incident = { id: 'i', title: 'Outage', status: 'investigating', impact: 'major', started_at: '2026-12-01T00:00:00Z', updates: [] }
beforeEach(async () => {
  vi.resetAllMocks()
  api.get.mockImplementation((path: string) => Promise.resolve(path.endsWith('/incidents') ? [incident] : []))
  render(<StatusPageIncidents page={{ id: 'p', name: 'Acme', slug: 'acme', enabled: true, souls: [] }} souls={[]} onClose={() => {}} />)
  await screen.findByText('Outage')
})
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })

it('keeps the update text when posting it failed', async () => {
  const box = () => screen.getByLabelText('Update message for Outage')
  type('Update message for Outage', 'We found the cause')
  api.post.mockRejectedValueOnce(new Error('no cluster leader'))
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Post update' })) })
  expect(screen.getByRole('alert')).toHaveTextContent('no cluster leader')
  expect(box()).toHaveValue('We found the cause')

  api.post.mockResolvedValueOnce({})
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Post update' })) })
  expect(box()).toHaveValue('')
})

it('posts an incident once however often the button is pressed', async () => {
  let done: (value: unknown) => void = () => {}
  api.post.mockReturnValue(new Promise((resolve) => { done = resolve }))
  const form = within(screen.getByRole('form', { name: 'Create incident' }))
  type('Title', 'Login fails')
  type(/^Message/, 'Looking into it')
  const button = form.getByRole('button', { name: 'Create incident' })
  fireEvent.click(button)
  fireEvent.click(button)
  expect(api.post).toHaveBeenCalledTimes(1)
  await act(async () => { done({}) })
  type('Title', 'Another')
  type(/^Message/, 'Text')
  expect(button).toBeEnabled()
})
