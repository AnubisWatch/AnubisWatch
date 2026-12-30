import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Alerts } from './Alerts'

const mocks = vi.hoisted(() => ({ update: vi.fn(), config: {} as Record<string, unknown> }))
vi.mock('../api/hooks', () => ({
  useAuth: () => ({ user: null }),
  useChannels: () => ({ channels: [{ id: 'c', name: 'Mail', type: 'email', enabled: true, config: mocks.config }], loading: false, updateChannel: mocks.update, refetch: vi.fn() }),
  useRules: () => ({ rules: [], loading: false, refetch: vi.fn() }),
  useIncidents: () => ({ incidents: [], loading: false, refetch: vi.fn() }),
}))

const mail = { smtp_host: 'mail.example.com', smtp_port: 587, from: 'a@example.com', to: ['b@example.com'], password: '[REDACTED]' }
const saveWith = async (config: object, username?: string) => {
  mocks.config = { ...mail, ...config }
  render(<MemoryRouter><Alerts /></MemoryRouter>)
  fireEvent.click(screen.getByRole('tab', { name: /channels/i }))
  fireEvent.click(screen.getByRole('button', { name: /edit.*Mail/i }))
  const form = within(screen.getByRole('dialog'))
  if (username !== undefined) fireEvent.change(form.getByLabelText(/SMTP Username/), { target: { value: username } })
  await act(async () => { fireEvent.click(form.getByRole('button', { name: 'Save Channel' })) })
  return mocks.update.mock.calls[0][1].config
}
beforeEach(() => { mocks.update.mockReset() })

it('sends an emptied user name as empty', async () => {
  expect((await saveWith({ username: 'bot' }, '')).username).toBe('')
})
it('leaves an untouched user name and password alone', async () => {
  expect(await saveWith({ username: 'bot' })).toMatchObject({ username: 'bot', password: '[REDACTED]' })
})
it('does not clear a value it was not allowed to show', async () => {
  expect((await saveWith({ username: '[REDACTED]' })).username).toBe('[REDACTED]')
})
it('does not add a user name nobody stored', async () => {
  expect(await saveWith({})).not.toHaveProperty('username')
})
