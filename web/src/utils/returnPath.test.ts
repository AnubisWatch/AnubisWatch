import { beforeEach, describe, expect, it, vi } from 'vitest'
import { forgetReturnPath, rememberReturnPath, returnAfterSSO, takeReturnPath, takeSSOReturnPath } from './returnPath'

const at = (path: string) => window.history.replaceState({}, '', path)

describe('return path', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
    at('/')
  })

  it('returns to the page once', () => {
    at('/souls/s1?tab=checks')
    rememberReturnPath()
    at('/login')
    rememberReturnPath() // a sign-in page does not replace it
    expect(takeReturnPath()).toBe('/souls/s1?tab=checks')
    expect(takeReturnPath()).toBe('/')
  })

  it('starts afresh after signing out', () => {
    at('/souls')
    rememberReturnPath()
    forgetReturnPath()
    expect(takeReturnPath()).toBe('/')
  })

  it('returns after single sign-on only when that was used', () => {
    at('/incidents')
    rememberReturnPath()
    expect(takeSSOReturnPath()).toBe('/')
    returnAfterSSO()
    expect(takeSSOReturnPath()).toBe('/incidents')
    expect(takeSSOReturnPath()).toBe('/')
  })

  it('never leaves the dashboard', () => {
    window.sessionStorage.setItem('anubis.return_path', '//example.com/')
    expect(takeReturnPath()).toBe('/')
  })

  it('opens the overview when storage is blocked', () => {
    const blocked = vi.spyOn(window, 'sessionStorage', 'get').mockImplementation(() => {
      throw new Error('blocked')
    })
    at('/souls')
    rememberReturnPath()
    expect(takeReturnPath()).toBe('/')
    blocked.mockRestore()
  })
})
