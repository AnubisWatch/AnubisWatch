import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { useSoulStore } from '../stores/soulStore'
import { Souls } from './Souls'

// The page with its real store: the other tests replace the store with one that
// rejects, which the real one did not do.
const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('../api/client', async () => ({ ...(await vi.importActual<object>('../api/client')), api }))

const web = { id: 's1', name: 'Shop', type: 'http', target: 'https://shop.example', enabled: true, weight: 60, timeout: 10, status: 'healthy' }
const list = (...souls: object[]) => ({ data: souls, pagination: { total: souls.length, has_more: false } })
const show = async () => {
  render(<MemoryRouter><Souls /></MemoryRouter>)
  await act(async () => {})
}

beforeEach(() => {
  vi.resetAllMocks()
  useSoulStore.setState(useSoulStore.getInitialState(), true)
  api.get.mockResolvedValue(list(web))
  window.alert = vi.fn()
})

describe('a refused change', () => {
  const fillAndCreate = async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Add Monitor' }))
    fireEvent.change(screen.getByPlaceholderText('e.g., Production API'), { target: { value: 'API' } })
    fireEvent.change(screen.getByTestId('soul-target'), { target: { value: 'https://api.example' } })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Create Monitor' })) })
  }

  it('keeps the new monitor form open and says why', async () => {
    await show()
    api.post.mockRejectedValue(new ApiError(400, { error: 'config error: target' }))
    await fillAndCreate()
    expect(window.alert).toHaveBeenCalledWith('Failed to create monitor: config error: target')
    expect(screen.getByPlaceholderText('e.g., Production API')).toHaveValue('API')
  })

  it('shows a reached quota in the form', async () => {
    await show()
    api.post.mockRejectedValue(new ApiError(409, { error: 'quota', code: 'quota_exceeded', quota: 'max_souls', limit: 2 }))
    await fillAndCreate()
    expect(screen.getByRole('alert')).toHaveTextContent('Quota reached')
  })

  it('closes the form when the monitor was created', async () => {
    await show()
    api.post.mockResolvedValue({ ...web, id: 's2', name: 'API' })
    await fillAndCreate()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(window.alert).not.toHaveBeenCalled()
  })

  it('is reported when pausing and deleting', async () => {
    await show()
    api.put.mockRejectedValue(new Error('no leader'))
    fireEvent.click(screen.getByRole('button', { name: 'Pause Shop' }))
    await waitFor(() => expect(window.alert).toHaveBeenCalledWith('Failed to update monitor: no leader'))
    api.delete.mockRejectedValue(new Error('no leader'))
    fireEvent.click(screen.getByRole('button', { name: 'Delete monitor Shop' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm deletion of Shop' }))
    await waitFor(() => expect(window.alert).toHaveBeenCalledWith('Failed to delete monitor: no leader'))
    expect(screen.getByText('Shop')).toBeInTheDocument()
  })
})

describe('the list', () => {
  it('does not claim there are no monitors when it could not be loaded', async () => {
    api.get.mockRejectedValue(new Error('storage offline'))
    await show()
    expect(screen.queryByText('No monitors yet')).toBeNull()
    expect(screen.getByRole('alert')).toHaveTextContent('storage offline')
    expect(screen.queryByText('0')).toBeNull()
  })

  it('does not claim it while loading', async () => {
    api.get.mockReturnValue(new Promise(() => {}))
    await show()
    expect(screen.queryByText('No monitors yet')).toBeNull()
  })

  it('says so when there are none', async () => {
    api.get.mockResolvedValue(list())
    await show()
    expect(screen.getByText('No monitors yet')).toBeInTheDocument()
  })

  it('calls a paused monitor paused, not by its last result', async () => {
    api.get.mockResolvedValue(list(web, { ...web, id: 's2', name: 'Old', enabled: false }))
    await show()
    const row = (name: string) => screen.getByText(name).closest('tr')!
    expect(row('Shop')).toHaveTextContent('Healthy')
    expect(row('Old')).toHaveTextContent('Paused')
    expect(row('Old')).not.toHaveTextContent('Healthy')
  })
})
