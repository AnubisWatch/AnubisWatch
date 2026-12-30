import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { ClusterPeer } from '../api/hooks'
import { DiskFree, MemoryUse, ServerWarnings } from './ServerMemory'

const MB = 1024 ** 2
const server = (id: string, used?: number, limit = 768): ClusterPeer => ({
  id, name: id, address: '', state: 'follower', last_contact: '', is_leader: false, region: '',
  ...(used === undefined ? {} : { memory: { used_bytes: used * MB, limit_bytes: limit * MB, low: limit > 0 && used / limit >= 0.7 } }),
})

describe('MemoryUse', () => {
  it('shows need and limit', () => {
    render(<MemoryUse memory={server('a', 384).memory} />)
    expect(screen.getByText('384 MB of 768 MB')).toBeInTheDocument()
    expect(screen.getByRole('meter', { name: 'Memory needed' })).toHaveAttribute('aria-valuenow', '50')
  })

  it('shows only the need without a known limit', () => {
    render(<MemoryUse memory={server('a', 1536, 0).memory} />)
    expect(screen.getByText('1.5 GB')).toBeInTheDocument()
    expect(screen.queryByRole('meter')).not.toBeInTheDocument()
  })

  it('says so when a server did not report', () => {
    render(<MemoryUse memory={undefined} />)
    expect(screen.getByText('Unknown')).toBeInTheDocument()
  })
})

describe('ServerWarnings', () => {
  it('stays away while there is enough', () => {
    const { container, rerender } = render(<ServerWarnings peers={[server('a', 200), server('old')]} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<ServerWarnings peers={null} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('names the servers that run low', () => {
    const { rerender } = render(<ServerWarnings peers={[server('a', 600), server('b', 100)]} />)
    expect(screen.getByRole('alert')).toHaveTextContent('A server is running low on memory')
    expect(screen.getByRole('listitem')).toHaveTextContent('a: the data needs 600 MB of 768 MB.')
    rerender(<ServerWarnings peers={[server('a', 600), server('b', 700)]} />)
    expect(screen.getByRole('alert')).toHaveTextContent('2 servers are running low')
  })

  it('does not name a server that is alone', () => {
    render(<ServerWarnings peers={[server('standalone', 600)]} />)
    expect(screen.getByRole('alert')).toHaveTextContent('This server is running low on memory')
    expect(screen.getByRole('listitem')).toHaveTextContent(/^the data needs/)
  })
})

describe('disk space', () => {
  const GB = 1024 ** 3
  const disk = (id: string, free: number, low: boolean): ClusterPeer => ({ ...server(id), disk: { free_bytes: free * GB, total_bytes: 40 * GB, low } })

  it('shows what is free, or that the server did not say', () => {
    const { rerender } = render(<DiskFree disk={disk('a', 33, false).disk} />)
    expect(screen.getByText('33 GB free')).toBeInTheDocument()
    rerender(<DiskFree disk={undefined} />)
    expect(screen.getByText('Unknown')).toBeInTheDocument()
  })

  it('warns about the servers whose disk is almost full', () => {
    const { container, rerender } = render(<ServerWarnings peers={[disk('a', 33, false)]} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<ServerWarnings peers={[disk('a', 0.5, true), disk('b', 33, false)]} />)
    expect(screen.getByRole('alert')).toHaveTextContent('A server is running low on disk space')
    expect(screen.getByRole('listitem')).toHaveTextContent('a: 512 MB of 40 GB are free where it keeps its data.')
  })
})
