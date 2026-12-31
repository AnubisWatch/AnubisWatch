import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import App from './App'

vi.mock('./api/hooks', () => ({ useAuth: () => ({ isAuthenticated: true, loading: false, unavailable: false, user: {} }) }))
vi.mock('./hooks/useWebSocket', () => ({ WebSocketProvider: ({ children }: { children: React.ReactNode }) => children }))
vi.mock('./components/Layout', () => ({ Layout: () => null }))

function Where() {
  return <output>{useLocation().pathname}</output>
}
const open = () => render(<MemoryRouter><App /><Where /></MemoryRouter>)

beforeEach(() => window.sessionStorage.clear())

it('opens the page that was asked for after single sign-on', async () => {
  window.sessionStorage.setItem('anubis.return_path', '/incidents')
  window.sessionStorage.setItem('anubis.return_after_sso', '1')
  open()
  await waitFor(() => expect(screen.getByText('/incidents')).toBeInTheDocument())
})

it('stays on the overview otherwise', async () => {
  window.sessionStorage.setItem('anubis.return_path', '/incidents')
  open()
  await new Promise((r) => setTimeout(r, 0))
  expect(screen.getByText('/')).toBeInTheDocument()
})
