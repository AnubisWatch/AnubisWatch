import { act, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { ApiKeysPanel } from './ApiKeysPanel'
import { MembersPanel } from './MembersPanel'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../api/client', () => ({ api }))
vi.mock('../api/authEvents', async () => ({ ...(await vi.importActual<object>('../api/authEvents')), getLastKnownUser: () => ({ id: 'u', role: 'owner' }) }))
vi.mock('../utils/permissions', () => ({ useCan: () => () => true }))
const panels = [['API keys', ApiKeysPanel, 'No API keys yet.'], ['invitations', MembersPanel, 'No pending invitations.']] as const
beforeEach(() => { api.get.mockReset() })

it.each(panels)('does not claim there are no %s after an error', async (_, Panel, none) => {
  api.get.mockImplementation(() => Promise.reject(new Error('offline')))
  render(<Panel />)
  await act(async () => {})
  expect(screen.getByRole('alert')).toHaveTextContent('offline')
  expect(screen.queryByText(none)).toBeNull()
})

it.each(panels)('does not claim there are no %s while loading', (_, Panel, none) => {
  api.get.mockReturnValue(new Promise(() => {}))
  render(<Panel />)
  expect(screen.queryByText(none)).toBeNull()
})

it.each(panels)('says when there are no %s', async (_, Panel, none) => {
  api.get.mockResolvedValue([])
  render(<Panel />)
  expect(await screen.findByText(none)).toBeInTheDocument()
})
