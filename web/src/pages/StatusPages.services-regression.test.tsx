import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { StatusPages } from './StatusPages'

const hook = vi.hoisted(() => ({ souls: {} as object }))
vi.mock('../api/hooks', async () => ({
  ...(await vi.importActual<object>('../api/hooks')),
  useSouls: () => ({ souls: [], ...hook.souls }),
  useStatusPages: () => ({ pages: [], loading: false, error: null, refetch: vi.fn() }),
}))
const none = 'No monitors yet. Add one first.'

it.each([
  [{ loading: true, error: null }, 'Loading monitors…'],
  [{ loading: false, error: 'offline' }, 'Monitors could not be loaded: offline'],
  [{ loading: false, error: null }, none],
])('describes the service list for %o', (state, text) => {
  hook.souls = state
  render(<MemoryRouter><StatusPages /></MemoryRouter>)
  fireEvent.click(screen.getAllByRole('button', { name: /Create.*Page|New Page|Add.*Page/i })[0])
  expect(screen.getByText(text)).toBeInTheDocument()
  if (text !== none) expect(screen.queryByText(none)).toBeNull()
})
