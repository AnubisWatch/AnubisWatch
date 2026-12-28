import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { signInAfterPasswordChange } from './authEvents'
import { api } from './client'

const original = window.location
let href = ''
const answer = (status: number, error: string) =>
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status, json: async () => ({ error }) }))

beforeEach(() => {
  href = ''
  Object.defineProperty(window, 'location', { configurable: true, value: { get href() { return href }, set href(v: string) { href = v } } })
})
afterEach(() => {
  vi.unstubAllGlobals()
  Object.defineProperty(window, 'location', { configurable: true, value: original })
})

// The server answers a mistyped current password with 401, which signed the
// user out before they could read the message.
it('keeps the session after a wrong current password', async () => {
  answer(401, 'current password is incorrect')
  await expect(api.put('/auth/change-password', {})).rejects.toThrow('current password is incorrect')
  expect(href).toBe('')
})

it('still ends an expired session', async () => {
  answer(401, 'invalid or expired token')
  await expect(api.put('/auth/change-password', {})).rejects.toThrow('invalid or expired token')
  expect(href).toBe('/login')
  href = ''
  answer(401, 'current password is incorrect')
  await expect(api.get('/souls')).rejects.toThrow()
  expect(href).toBe('/login')
})

// A live refresh that gets its 401 meanwhile replaced the explained sign-in.
it('does not redirect again on the way to the sign-in page', async () => {
  answer(401, 'invalid or expired token')
  signInAfterPasswordChange()
  await expect(api.get('/souls')).rejects.toThrow()
  expect(href).toBe('/login?password_changed=1')
})
