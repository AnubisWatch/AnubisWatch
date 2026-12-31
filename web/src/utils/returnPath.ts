// The page a visitor asked for before signing in, kept for this tab only.
const PATH_KEY = 'anubis.return_path'
const SSO_KEY = 'anubis.return_after_sso'
const SIGN_IN_PAGES = ['/login', '/forgot-password', '/reset-password', '/accept-invite']

const store = (): Storage | null => {
  try {
    return window.sessionStorage
  } catch {
    return null // storage is blocked: sign-in opens the overview
  }
}

export function rememberReturnPath() {
  const { pathname, search } = window.location
  if (SIGN_IN_PAGES.includes(pathname)) return
  store()?.setItem(PATH_KEY, pathname + search)
}

export function forgetReturnPath() {
  store()?.removeItem(PATH_KEY)
  store()?.removeItem(SSO_KEY)
}

export function takeReturnPath(): string {
  const path = store()?.getItem(PATH_KEY) ?? ''
  forgetReturnPath()
  return /^\/(?!\/)/.test(path) ? path : '/'
}

/** Single sign-on leaves the dashboard and comes back to "/". */
export function returnAfterSSO() {
  store()?.setItem(SSO_KEY, '1')
}

/** The page to open after a single sign-on that has just ended, or "/". */
export function takeSSOReturnPath(): string {
  return store()?.getItem(SSO_KEY) ? takeReturnPath() : '/'
}
