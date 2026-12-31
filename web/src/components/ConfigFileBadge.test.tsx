import { render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const get = vi.fn()
vi.mock('../api/client', () => ({ api: { get: (path: string) => get(path) } }))

describe('ConfigFileBadge', () => {
  beforeEach(() => {
    vi.resetModules()
    get.mockReset()
  })

  it('marks only what the config file defines, with one request', async () => {
    const { ConfigFileBadge } = await import('./ConfigFileBadge')
    get.mockResolvedValue({ ids: ['a', 'r'] })
    render(
      <>
        <p>own<ConfigFileBadge id="own" changes="fixed" /></p>
        <p>a<ConfigFileBadge id="a" changes="fixed" /></p>
        <p>r<ConfigFileBadge id="r" changes="untilRestart" /></p>
      </>,
    )
    expect(await screen.findByTitle(/Change it there and restart/)).toBeInTheDocument()
    expect(screen.getByTitle(/last until the server restarts/)).toBeInTheDocument()
    expect(screen.getByText('own').textContent).toBe('own')
    expect(get).toHaveBeenCalledTimes(1)
  })

  it('shows nothing when the list is not available, and asks again later', async () => {
    const { ConfigFileBadge } = await import('./ConfigFileBadge')
    get.mockRejectedValueOnce(new Error('HTTP 404')).mockResolvedValue({ ids: ['a'] })
    const first = render(<ConfigFileBadge id="a" changes="fixed" />)
    await waitFor(() => expect(get).toHaveBeenCalledTimes(1))
    expect(first.container).toBeEmptyDOMElement()
    first.unmount()
    render(<ConfigFileBadge id="a" changes="fixed" />)
    expect(await screen.findByText('Config file')).toBeInTheDocument()
  })
})
