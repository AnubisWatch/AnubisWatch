import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ForcedPasswordChange } from './ChangePasswordForm'
import { Settings } from '../pages/Settings'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('../api/client', () => ({ api }))
vi.mock('../api/hooks', async () => ({
  ...(await vi.importActual<object>('../api/hooks')),
  useAuth: () => ({ user: { id: 'u', email: 'a@example.test', role: 'owner' } }),
  useStats: () => ({ data: null }),
}))

const original = window.location
let href = ''
beforeEach(() => {
  href = ''
  api.get.mockResolvedValue({})
  Object.defineProperty(window, 'location', { configurable: true, value: { origin: 'http://x', get href() { return href }, set href(v: string) { href = v } } })
})
afterEach(() => { Object.defineProperty(window, 'location', { configurable: true, value: original }) })

const change = async () => {
  for (const label of ['Current password', 'New password', 'Confirm new password']) fireEvent.change(screen.getByLabelText(label), { target: { value: 'Correct-horse-1' } })
  await act(async () => { fireEvent.submit(screen.getByLabelText('New password').closest('form')!) })
}
const settings = async () => {
  render(<MemoryRouter><Settings /></MemoryRouter>)
  await act(async () => {})
  fireEvent.click(screen.getByRole('tab', { name: /Security/ }))
}

// The server ends every session of the account when its password changes.
it('Settings: asks to sign in with the new password', async () => {
  api.put.mockResolvedValue(undefined)
  await settings()
  await change()
  expect(href).toBe('/login?password_changed=1')
})

it('first sign-in: asks to sign in with the new password', async () => {
  api.put.mockResolvedValue(undefined)
  render(<ForcedPasswordChange />)
  await change()
  expect(href).toBe('/login?password_changed=1')
})

it('stays on the page when the change is refused', async () => {
  api.put.mockImplementation(() => Promise.reject(new Error('current password is incorrect')))
  await settings()
  await change()
  expect(screen.getByRole('alert')).toHaveTextContent('current password is incorrect')
  expect(href).toBe('')
})
