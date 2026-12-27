import { describe, expect, it } from 'vitest'
import type { ClusterPeer } from '../api/hooks'
import { pendingUpdate } from './versions'

const peer = (id: string, version?: string, state = 'follower') => ({ id, name: id, version, state }) as ClusterPeer
const behind = (...peers: ClusterPeer[]) => {
  const result = pendingUpdate(peers)
  return result && [result.newest, ...result.behind.map((p) => p.id)]
}

describe('pendingUpdate', () => {
  it('has nothing to say when all run the same version or none reports one', () => {
    expect(behind(peer('a', 'v0.6.0', 'leader'), peer('b', 'v0.6.0'))).toBeNull()
    expect(behind(peer('a', undefined, 'leader'), peer('b'))).toBeNull()
  })

  it('compares versions as numbers', () => {
    expect(behind(peer('a', 'v0.5.9', 'leader'), peer('b', 'v0.5.22'), peer('c', 'v0.5.10'))).toEqual(['v0.5.22', 'a', 'c'])
    expect(behind(peer('a', 'v1.0.0'), peer('b', 'v0.9.9'))).toEqual(['v1.0.0', 'b'])
  })

  it('counts a server that reports no version as behind', () => {
    expect(behind(peer('a', 'v0.5.22'), peer('b'))).toEqual(['v0.5.22', 'b'])
  })

  it('leaves out servers that do not answer', () => {
    expect(behind(peer('a', 'v0.5.22'), peer('b', undefined, 'unreachable'))).toBeNull()
  })

  it('does not guess about development builds', () => {
    expect(behind(peer('a', 'v0.5.22'), peer('b', 'dev'))).toBeNull()
  })
})
