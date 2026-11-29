import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { LocationsPanel } from './LocationsPanel'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../api/client', () => ({ api }))

const now = Date.now()
const loc = (over: object) => ({
  jackal_id: 'tr-1', region: 'tr', status: 'alive', latency_ms: 40,
  checked_at: new Date(now - 10_000).toISOString(), primary: false, stale: false, ...over,
})

describe('LocationsPanel', () => {
  beforeEach(() => vi.clearAllMocks())
  afterEach(cleanup)

  it('lists every prober with its result, marking the primary and flagging a disagreement', async () => {
    api.get.mockResolvedValue({
      soul_id: 's1',
      locations: [
        loc({ jackal_id: 'tr-1', primary: true, status: 'degraded', latency_ms: 40 }),
        loc({ jackal_id: 'us-1', region: 'us', status: 'dead', latency_ms: 300 }),
      ],
    })
    render(<LocationsPanel soulId="s1" />)

    expect(await screen.findByTestId('location-tr-1')).toHaveTextContent('primary')
    expect(api.get).toHaveBeenCalledWith('/souls/s1/locations')
    expect(screen.getByTestId('location-us-1')).toHaveTextContent('dead')
    expect(screen.getByTestId('location-us-1')).toHaveTextContent('300 ms')
    expect(screen.getByTestId('locations-disagree')).toBeInTheDocument()
  })

  it('does not call a stale result a disagreement, and labels it', async () => {
    api.get.mockResolvedValue({
      soul_id: 's1',
      locations: [
        loc({ jackal_id: 'tr-1', primary: true }),
        loc({ jackal_id: 'us-1', status: 'dead', stale: true, checked_at: new Date(now - 600_000).toISOString() }),
      ],
    })
    render(<LocationsPanel soulId="s1" />)
    expect(await screen.findByTestId('location-us-1')).toHaveTextContent('stale')
    expect(screen.queryByTestId('locations-disagree')).not.toBeInTheDocument()
  })

  it('renders nothing for a single prober or when the request fails', async () => {
    api.get.mockResolvedValue({ soul_id: 's1', locations: [loc({ primary: true })] })
    const { container, rerender } = render(<LocationsPanel soulId="s1" />)
    await vi.waitFor(() => expect(api.get).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()

    api.get.mockRejectedValue(new Error('boom'))
    rerender(<LocationsPanel soulId="s2" />)
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledWith('/souls/s2/locations'))
    expect(container).toBeEmptyDOMElement()
  })
})
