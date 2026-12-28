import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { StatusPages } from './StatusPages'

const hooks = vi.hoisted(() => ({ deletePage: vi.fn() }))
vi.mock('../api/hooks', async () => ({
  ...(await vi.importActual<object>('../api/hooks')),
  useSouls: () => ({ souls: [] }),
  useStatusPages: () => ({ pages: [{ id: 'p', name: 'Acme', slug: 'acme', enabled: true, souls: [] }], loading: false, error: null, refetch: vi.fn(), createPage: vi.fn(), updatePage: vi.fn(), deletePage: hooks.deletePage }),
}))

const clipboard = (value: unknown) => Object.defineProperty(navigator, 'clipboard', { configurable: true, value })
const click = (name: RegExp) => act(async () => { fireEvent.click(screen.getByRole('button', { name })) })

beforeEach(() => { vi.resetAllMocks(); render(<MemoryRouter><StatusPages /></MemoryRouter>) })

it('reports a page that could not be deleted', async () => {
  hooks.deletePage.mockRejectedValue(new Error('no cluster leader'))
  await click(/^Delete.*Acme/)
  await click(/Confirm deletion of Acme/)
  expect(screen.getByRole('alert')).toHaveTextContent('no cluster leader')
})

it('shows the address when the browser cannot copy it', async () => {
  // Over plain http the browser offers no clipboard.
  clipboard(undefined)
  await click(/Copy URL/)
  expect(screen.getByRole('alert')).toHaveTextContent('/status/acme')
})

it('says nothing when both work', async () => {
  clipboard({ writeText: vi.fn().mockResolvedValue(undefined) })
  await click(/Copy URL/)
  expect(screen.getByText('Copied!')).toBeInTheDocument()
  hooks.deletePage.mockResolvedValue(undefined)
  await click(/^Delete.*Acme/)
  await click(/Confirm deletion of Acme/)
  expect(screen.queryByRole('alert')).toBeNull()
})
