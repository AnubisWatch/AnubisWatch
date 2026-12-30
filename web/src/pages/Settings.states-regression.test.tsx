import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Settings } from './Settings'

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), stats: { data: null } as Record<string, unknown> }))
vi.mock('../api/client', () => ({ api: { get: mocks.get, put: mocks.put } }))
vi.mock('../api/hooks', async () => ({
  ...(await vi.importActual<object>('../api/hooks')),
  useAuth: () => ({ user: { id: 'u', email: 'a@example.test', role: 'owner', workspace: 'default' } }),
  useStats: () => mocks.stats,
}))
vi.mock('../components/WorkspaceQuotaPanel', () => ({ WorkspaceQuotaPanel: () => null }))

const config = { instance_name: 'Prod', timezone: 'UTC', theme: 'dark', retention_days: 30, storage_path: '/data', auth_enabled: true, mcp_enabled: true, websocket_enabled: true }
const show = async () => {
  render(<MemoryRouter><Settings /></MemoryRouter>)
  await act(async () => {})
}
const tab = (name: RegExp) => fireEvent.click(screen.getByRole('tab', { name }))
beforeEach(() => {
  mocks.get.mockReset().mockResolvedValue(config)
  mocks.stats = { data: null }
})

it('does not call authentication disabled when the settings could not be loaded', async () => {
  mocks.get.mockReturnValue(Promise.reject(new Error('offline')))
  await show()
  expect(screen.getByRole('alert')).toHaveTextContent('offline')
  expect(screen.getByRole('textbox', { name: 'Instance Name' })).toBeDisabled()
  tab(/Security/)
  expect(screen.queryByText('Disabled')).toBeNull()
  expect(screen.getAllByText('Unknown')).toHaveLength(3)
  tab(/Storage/)
  expect(screen.queryByDisplayValue('Never pruned')).toBeNull()
})

it('shows loaded settings', async () => {
  await show()
  expect(screen.getByRole('textbox', { name: 'Instance Name' })).toBeEnabled()
  tab(/Security/)
  expect(screen.getAllByText('Enabled')).toHaveLength(3)
  tab(/Storage/)
  expect(screen.getByRole('textbox', { name: 'Data Retention (days)' })).toHaveValue('30')
  expect(screen.getByRole('textbox', { name: 'Storage Path' })).toHaveValue('/data')
  tab(/Integrations/)
  expect(screen.getByRole('textbox', { name: 'MCP Server Endpoint' })).toBeInTheDocument()
  expect(screen.getByRole('textbox', { name: 'WebSocket Endpoint' })).toBeInTheDocument()
})

it('keeps unsaved changes when refreshed', async () => {
  await show()
  fireEvent.change(screen.getByPlaceholderText('AnubisWatch Production'), { target: { value: 'Mine' } })
  mocks.get.mockResolvedValue({ ...config, timezone: 'Europe/Berlin' })
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Refresh configuration' })) })
  expect(screen.getByPlaceholderText('AnubisWatch Production')).toHaveValue('Mine')
  expect(screen.getByRole('combobox', { name: 'Timezone' })).toHaveValue('Europe/Berlin')
  mocks.put.mockResolvedValue({ ...config, instance_name: 'Mine' })
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Save Changes' })) })
  expect(mocks.put).toHaveBeenCalledWith('/config', { instance_name: 'Mine' })
})

it('shows counts without a bar that measures nothing', async () => {
  mocks.stats = { data: { judgments: { today: 12 }, souls: { total: 3 } } }
  await show()
  tab(/Storage/)
  const panel = screen.getByRole('tabpanel')
  expect(panel).toHaveTextContent("Today's Checks12")
  expect(panel).toHaveTextContent('Monitors3')
  expect(panel.querySelector('.w-3\\/4, .w-1\\/4')).toBeNull()
})

it('shows no zero before the counts are known', async () => {
  await show()
  tab(/Storage/)
  expect(screen.getByRole('tabpanel')).toHaveTextContent("Today's Checks—")
})
