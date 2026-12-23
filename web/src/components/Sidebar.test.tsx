import { beforeEach, describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { Sidebar } from '../components/Sidebar'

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
    expect(screen.getByText('"The Judgment Never Sleeps"')).toBeInTheDocument()
  })

  it('renders all navigation items', () => {
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    const navItems = ['Hall of Judgment', 'Essence', 'Weighings', 'Divine Warnings', 'Cries of Chaos', 'Sacred Rest', 'Voyages', 'Sacred Charts', 'Necropolis', 'Temple Squares', 'Pharaoh\'s Chamber']
    navItems.forEach(item => {
      expect(screen.getByText(item)).toBeInTheDocument()
    })
  })

  it.each([
    [souls({ healthy: 2 }), "Ma'at Balanced", '2 of 2 healthy'],
    [souls({ healthy: 1, dead: 1 }), 'Chaos Stirs', '1 of 2 healthy'],
    [souls({ healthy: 1, degraded: 1 }), 'Scales Trembling', '1 of 2 healthy'],
    [souls({ total: 0 }), 'Awaiting Judgment', 'No souls yet'],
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

    expect(await screen.findByText('Status unknown')).toBeInTheDocument()
    expect(screen.queryByText("Ma'at Balanced")).not.toBeInTheDocument()
  })

  it('renders logout button', () => {
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    expect(screen.getByText('Leave the Temple')).toBeInTheDocument()
  })

  it('renders Hall of Ma\'at section header', () => {
    render(
      <MemoryRouter>
        <Sidebar />
      </MemoryRouter>
    )

    expect(screen.getByText("Hall of Ma'at")).toBeInTheDocument()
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

      fireEvent.click(screen.getByText('Essence'))
      expect(onClose).toHaveBeenCalledTimes(1)
    })
  })
})
