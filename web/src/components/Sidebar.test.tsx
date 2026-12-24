import { beforeEach, describe, it, expect, vi } from 'vitest'
import { act, render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { Sidebar } from '../components/Sidebar'
import { WebSocketContext, type WebSocketMessage } from '../hooks/webSocketContext'

// Mock useAuth hook
vi.mock('../api/hooks', () => ({
  useAuth: () => ({
    logout: vi.fn(),
  }),
}))

const mockGet = vi.fn()
vi.mock('../api/client', () => ({ api: { get: (...args: unknown[]) => mockGet(...args) } }))

const souls = (counts: object) => ({ souls: { total: 2, healthy: 0, dead: 0, degraded: 0, ...counts } })

describe('Sidebar', () => {
  beforeEach(() => {
    mockGet.mockReset()
    mockGet.mockResolvedValue(souls({ healthy: 2 }))
  })

  it('renders Anubis logo and branding', () => {
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    expect(screen.getByText('Anubis')).toBeInTheDocument()
    expect(screen.getByText('Watch')).toBeInTheDocument()
  })

  it('renders all navigation items', () => {
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    const navItems = ['Overview', 'Monitors', 'Checks', 'Alerts', 'Incidents', 'Maintenance', 'Journeys', 'Dashboards', 'Cluster', 'Status Pages', 'Settings']
    navItems.forEach(item => {
      expect(screen.getByText(item)).toBeInTheDocument()
    })
  })

  it.each([
    [souls({ healthy: 2 }), "All systems healthy", '2 of 2 healthy'],
    [souls({ healthy: 1, dead: 1 }), '1 monitor is down', '1 of 2 healthy'],
    [souls({ healthy: 1, degraded: 1 }), '1 monitor is degraded', '1 of 2 healthy'],
    [souls({ total: 0 }), 'No monitors yet', 'Add one to start'],
  ])('shows the real overall state %#', async (stats, title, detail) => {
    mockGet.mockResolvedValue(stats)
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    expect(await screen.findByText(detail)).toBeInTheDocument()
    expect(screen.getByText(title)).toBeInTheDocument()
  })

  it('does not claim health when the state is unknown', async () => {
    mockGet.mockRejectedValue(new Error('offline'))
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    expect(await screen.findByText('No results yet')).toBeInTheDocument()
    expect(screen.queryByText("All systems healthy")).not.toBeInTheDocument()
  })

  it('renders logout button', () => {
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    expect(screen.getByText('Log out')).toBeInTheDocument()
  })

  it('names pages plainly and keeps the Egyptian name beside them', () => {
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    // The accessible name is the plain one only.
    expect(screen.getByRole('link', { name: 'Monitors' })).toHaveAttribute('href', '/souls')
    expect(screen.getByText('Essence')).toBeInTheDocument()
  })

  describe('mobile drawer', () => {
    it('is closed (off-canvas) by default', () => {
      const { container } = render(
        <MemoryRouter>
          <Sidebar />
        </MemoryRouter>
      )

      const aside = container.querySelector('aside')
      expect(aside?.className).toContain('-translate-x-full')
    })

    it('slides in and shows a backdrop when open', () => {
      const { container } = render(
        <MemoryRouter>
          <Sidebar open onClose={vi.fn()} />
        </MemoryRouter>
      )

      const aside = container.querySelector('aside')
      expect(aside?.className).toContain('translate-x-0')
      expect(container.querySelector('[aria-hidden="true"].fixed.inset-0')).toBeInTheDocument()
    })

    it('calls onClose when the backdrop is clicked', () => {
      const onClose = vi.fn()
      const { container } = render(
        <MemoryRouter>
          <Sidebar open onClose={onClose} />
        </MemoryRouter>
      )

      const backdrop = container.querySelector('[aria-hidden="true"].fixed.inset-0') as HTMLElement
      fireEvent.click(backdrop)
      expect(onClose).toHaveBeenCalledTimes(1)
    })

    it('calls onClose when the close button is clicked', () => {
      const onClose = vi.fn()
      render(
        <MemoryRouter>
          <Sidebar open onClose={onClose} />
        </MemoryRouter>
      )

      fireEvent.click(screen.getByLabelText('Close navigation menu'))
      expect(onClose).toHaveBeenCalledTimes(1)
    })

    it('calls onClose when Escape is pressed while open', () => {
      const onClose = vi.fn()
      render(
        <MemoryRouter>
          <Sidebar open onClose={onClose} />
        </MemoryRouter>
      )

      fireEvent.keyDown(document, { key: 'Escape' })
      expect(onClose).toHaveBeenCalledTimes(1)
    })

    it('ignores other keys while open', () => {
      const onClose = vi.fn()
      render(
        <MemoryRouter>
          <Sidebar open onClose={onClose} />
        </MemoryRouter>
      )

      fireEvent.keyDown(document, { key: 'Enter' })
      expect(onClose).not.toHaveBeenCalled()
    })

    it('does not listen for Escape while closed', () => {
      const onClose = vi.fn()
      render(
        <MemoryRouter>
          <Sidebar open={false} onClose={onClose} />
        </MemoryRouter>
      )

      fireEvent.keyDown(document, { key: 'Escape' })
      expect(onClose).not.toHaveBeenCalled()
    })

    it('calls onClose when a navigation link is clicked', () => {
      const onClose = vi.fn()
      render(
        <MemoryRouter>
          <Sidebar open onClose={onClose} />
        </MemoryRouter>
      )

      fireEvent.click(screen.getByText('Monitors'))
      expect(onClose).toHaveBeenCalledTimes(1)
    })
  })

  // It said "All systems healthy" for up to a minute after a monitor failed.
  it('follows a judgment that changes a status, and only those', async () => {
    vi.useFakeTimers()
    try {
      const view = (lastMessage: WebSocketMessage | null) => (
        <WebSocketContext.Provider value={{ connected: true, messages: [], send: vi.fn(), lastMessage, connect: vi.fn(), disconnect: vi.fn() }}>
          <MemoryRouter><Sidebar /></MemoryRouter>
        </WebSocketContext.Provider>
      )
      const judgment = (status: string): WebSocketMessage => ({ type: 'judgment', timestamp: '', payload: { soul_id: 'a', status } })
      const { rerender } = render(view(null))
      const settle = () => act(async () => { await vi.advanceTimersByTimeAsync(2_100) })
      rerender(view(judgment('alive')))
      await settle()
      expect(screen.getByText('All systems healthy')).toBeInTheDocument()
      const before = mockGet.mock.calls.length

      rerender(view(judgment('alive')))
      await settle()
      expect(mockGet).toHaveBeenCalledTimes(before)

      mockGet.mockResolvedValue(souls({ healthy: 1, dead: 1 }))
      rerender(view(judgment('dead')))
      await settle()
      expect(screen.getByText('1 monitor is down')).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })
})
