import { describe, it, expect, vi, beforeEach } from 'vitest'
import { waitFor } from '@testing-library/react'
import { useSoulStore } from './soulStore'

const mockGet = vi.fn()
const mockPost = vi.fn()
const mockPut = vi.fn()
const mockDelete = vi.fn()

vi.mock('../api/client', () => ({
  api: {
    get: (...args: unknown[]) => mockGet(...args as [string]),
    post: (...args: unknown[]) => mockPost(...args as [string, unknown?]),
    put: (...args: unknown[]) => mockPut(...args as [string, unknown?]),
    delete: (...args: unknown[]) => mockDelete(...args as [string]),
  },
}))

describe('useSoulStore', () => {
  beforeEach(() => {
    useSoulStore.setState({
      souls: [],
      pagination: null,
      loading: false,
      error: null,
      initialChecks: {},
    })
    mockGet.mockClear()
    mockPost.mockClear()
    mockPut.mockClear()
    mockDelete.mockClear()
  })

  it('fetchSouls loads souls successfully', async () => {
    const souls = [
      { id: '1', name: 'Soul 1', type: 'http', target: 'https://a.com', enabled: true, weight: 1, timeout: 5 },
      { id: '2', name: 'Soul 2', type: 'tcp', target: '10.0.0.1:80', enabled: true, weight: 1, timeout: 5 },
    ]
    mockGet.mockResolvedValue({ data: souls, pagination: { total: 2, has_more: false } })

    await useSoulStore.getState().fetchSouls()

    const state = useSoulStore.getState()
    expect(state.souls).toEqual(souls)
    expect(state.loading).toBe(false)
    expect(state.error).toBeNull()
    expect(state.pagination).toEqual({ total: 2, has_more: false })
  })

  it('fetchSouls accepts a response without pagination', async () => {
    mockGet.mockResolvedValue({ data: [] })
    await useSoulStore.getState().fetchSouls()
    expect(useSoulStore.getState().pagination).toBeNull()
  })

  it('fetchSouls sets error on failure', async () => {
    mockGet.mockRejectedValue(new Error('Network error'))

    await useSoulStore.getState().fetchSouls()

    const state = useSoulStore.getState()
    expect(state.loading).toBe(false)
    expect(state.error).toBe('Network error')
    expect(state.souls).toEqual([])
  })

  it('fetchSouls handles non-Error rejection', async () => {
    mockGet.mockRejectedValue('unexpected')

    await useSoulStore.getState().fetchSouls()

    const state = useSoulStore.getState()
    expect(state.error).toBe('Unknown error')
  })

  it('createSoul appends new soul', async () => {
    const newSoul = { id: '3', name: 'Soul 3', type: 'http', target: 'https://c.com', enabled: true, weight: 1, timeout: 5 }
    let resolveCheck: (value: unknown) => void = () => {}
    const checkPromise = new Promise((resolve) => {
      resolveCheck = resolve
    })
    mockPost
      .mockResolvedValueOnce(newSoul)
      .mockReturnValueOnce(checkPromise)

    const result = await useSoulStore.getState().createSoul({
      name: 'Soul 3',
      type: 'http',
      target: 'https://c.com',
      enabled: true,
      weight: 1,
      timeout: 5,
    })

    expect(result).toEqual(newSoul)
    expect(useSoulStore.getState().souls[0]).toMatchObject(newSoul)
    expect(useSoulStore.getState().loading).toBe(false)
    expect(useSoulStore.getState().initialChecks['3']).toBe('running')

    resolveCheck({
      id: 'judgment-1',
      soul_id: '3',
      status: 'passed',
      latency: 42,
      timestamp: '2026-05-02T09:10:00Z',
      region: 'default',
    })

    await waitFor(() => {
      expect(useSoulStore.getState().souls[0]).toMatchObject({
        id: '3',
        status: 'healthy',
        latency: 42,
        last_check: '2026-05-02T09:10:00Z',
      })
    })
    expect(useSoulStore.getState().initialChecks['3']).toBeUndefined()
    expect(mockPost).toHaveBeenCalledWith('/souls/3/check')
  })

  it('createSoul does not block creation when the background check fails', async () => {
    const newSoul = { id: '4', name: 'Soul 4', type: 'http', target: 'https://d.com', enabled: true, weight: 1, timeout: 5 }
    mockPost
      .mockResolvedValueOnce(newSoul)
      .mockRejectedValueOnce(new Error('check failed'))

    const result = await useSoulStore.getState().createSoul({
      name: 'Soul 4',
      type: 'http',
      target: 'https://d.com',
      enabled: true,
      weight: 1,
      timeout: 5,
    })

    expect(result).toEqual(newSoul)
    expect(useSoulStore.getState().souls).toContainEqual(newSoul)
    expect(useSoulStore.getState().error).toBeNull()

    await waitFor(() => {
      expect(useSoulStore.getState().initialChecks['4']).toBe('failed')
    })
  })

  it('retryInitialCheck updates a failed soul after a successful retry', async () => {
    useSoulStore.setState({
      souls: [{ id: '4', name: 'Soul 4', type: 'http', target: 'https://d.com', enabled: true, weight: 1, timeout: 5 }],
      initialChecks: { '4': 'failed' },
    })
    let resolveCheck: (value: unknown) => void = () => {}
    const checkPromise = new Promise((resolve) => {
      resolveCheck = resolve
    })
    mockPost.mockReturnValueOnce(checkPromise)

    const retry = useSoulStore.getState().retryInitialCheck('4')

    expect(useSoulStore.getState().initialChecks['4']).toBe('running')

    resolveCheck({
      id: 'judgment-2',
      soul_id: '4',
      status: 'failed',
      latency: 1200,
      timestamp: '2026-05-02T09:15:00Z',
      region: 'default',
    })

    await retry

    expect(useSoulStore.getState().souls[0]).toMatchObject({
      id: '4',
      status: 'unhealthy',
      latency: 1200,
      last_check: '2026-05-02T09:15:00Z',
    })
    expect(useSoulStore.getState().initialChecks['4']).toBeUndefined()
    expect(mockPost).toHaveBeenCalledWith('/souls/4/check')
  })

  it('createSoul rejects on failure', async () => {
    mockPost.mockRejectedValue(new Error('Create failed'))

    await expect(useSoulStore.getState().createSoul({
      name: 'Soul 3',
      type: 'http',
      target: 'https://c.com',
      enabled: true,
      weight: 1,
      timeout: 5,
    })).rejects.toThrow('Create failed')

    expect(useSoulStore.getState().error).toBe('Create failed')
  })

  it('updateSoul updates existing soul', async () => {
    useSoulStore.setState({
      souls: [{ id: '1', name: 'Soul 1', type: 'http', target: 'https://a.com', enabled: true, weight: 1, timeout: 5 }],
    })
    const updatedSoul = { id: '1', name: 'Soul 1 Updated', type: 'http', target: 'https://a.com', enabled: true, weight: 1, timeout: 5 }
    mockPut.mockResolvedValue(updatedSoul)

    const result = await useSoulStore.getState().updateSoul('1', { name: 'Soul 1 Updated' })

    expect(result).toEqual(updatedSoul)
    expect(mockPut).toHaveBeenCalledWith('/souls/1', {
      id: '1',
      name: 'Soul 1 Updated',
      type: 'http',
      target: 'https://a.com',
      enabled: true,
      weight: 1,
      timeout: 5,
    })
    expect(useSoulStore.getState().souls[0].name).toBe('Soul 1 Updated')
  })

  it('updateSoul preserves unrelated souls', async () => {
    useSoulStore.setState({ souls: [
      { id: '1', name: 'One', type: 'http', target: '', enabled: true, weight: 1, timeout: 1 },
      { id: '2', name: 'Two', type: 'http', target: '', enabled: true, weight: 1, timeout: 1 },
    ] })
    mockPut.mockResolvedValue({ id: '1', name: 'Changed', type: 'http', target: '', enabled: true, weight: 1, timeout: 1 })
    await useSoulStore.getState().updateSoul('1', { name: 'Changed' })
    expect(useSoulStore.getState().souls[1].name).toBe('Two')
  })

  it('updateSoul rejects on failure', async () => {
    mockPut.mockRejectedValue(new Error('Update failed'))

    await expect(useSoulStore.getState().updateSoul('1', { name: 'X' })).rejects.toThrow('Update failed')

    expect(useSoulStore.getState().error).toBe('Update failed')
  })

  it('deleteSoul removes soul from list', async () => {
    useSoulStore.setState({
      souls: [
        { id: '1', name: 'Soul 1', type: 'http', target: 'https://a.com', enabled: true, weight: 1, timeout: 5 },
        { id: '2', name: 'Soul 2', type: 'tcp', target: '10.0.0.1:80', enabled: true, weight: 1, timeout: 5 },
      ],
    })
    mockDelete.mockResolvedValue(undefined)

    await useSoulStore.getState().deleteSoul('1')

    expect(useSoulStore.getState().souls).toHaveLength(1)
    expect(useSoulStore.getState().souls[0].id).toBe('2')
    expect(useSoulStore.getState().loading).toBe(false)
  })

  it('deleteSoul rejects on failure', async () => {
    mockDelete.mockRejectedValue(new Error('Delete failed'))

    await expect(useSoulStore.getState().deleteSoul('1')).rejects.toThrow('Delete failed')

    expect(useSoulStore.getState().error).toBe('Delete failed')
  })

  it('covers empty API results and disabled creation', async () => {
    mockGet.mockResolvedValueOnce(null)
    await useSoulStore.getState().fetchSouls()
    expect(useSoulStore.getState().loading).toBe(false)

    const disabled = { id: 'd', name: 'Disabled', type: 'http', target: '', enabled: false, weight: 1, timeout: 1 }
    mockPost.mockResolvedValueOnce(disabled)
    await expect(useSoulStore.getState().createSoul(disabled)).resolves.toEqual(disabled)
    expect(mockPost).toHaveBeenCalledTimes(1)

    mockPost.mockResolvedValueOnce(null)
    await expect(useSoulStore.getState().createSoul(disabled)).resolves.toBeNull()
  })

  it('covers unknown judgment status and keeps unrelated souls unchanged', async () => {
    useSoulStore.setState({ souls: [
      { id: 'x', name: 'X', type: 'http', target: '', enabled: true, weight: 1, timeout: 1 },
      { id: 'y', name: 'Y', type: 'http', target: '', enabled: true, weight: 1, timeout: 1 },
    ] })
    mockPost.mockResolvedValueOnce({ status: 'other', latency: 0, timestamp: 'now' })
    await useSoulStore.getState().retryInitialCheck('x')
    expect(useSoulStore.getState().souls).toMatchObject([{ id: 'x', status: 'unknown' }, { id: 'y' }])
  })

  it('covers update without an existing soul, null result, and non-Error failures', async () => {
    mockPut.mockResolvedValueOnce(null)
    await expect(useSoulStore.getState().updateSoul('missing', { name: 'X' })).resolves.toBeNull()
    expect(mockPut).toHaveBeenCalledWith('/souls/missing', { name: 'X' })

    mockPost.mockRejectedValueOnce('create')
    await expect(useSoulStore.getState().createSoul({ name: 'X', type: 'http', target: '', enabled: false, weight: 1, timeout: 1 })).rejects.toBe('create')
    expect(useSoulStore.getState().error).toBe('Unknown error')
    mockPut.mockRejectedValueOnce('update')
    await expect(useSoulStore.getState().updateSoul('x', {})).rejects.toBe('update')
    expect(useSoulStore.getState().error).toBe('Unknown error')
    mockDelete.mockRejectedValueOnce('delete')
    await expect(useSoulStore.getState().deleteSoul('x')).rejects.toBe('delete')
    expect(useSoulStore.getState().error).toBe('Unknown error')
  })
})
