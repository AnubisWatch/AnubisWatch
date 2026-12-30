import type { ClusterPeer } from '../api/hooks'

const parse = (version: string | undefined) => /^v?(\d+)\.(\d+)\.(\d+)$/.exec(version ?? '')?.slice(1).map(Number)

/**
 * The newest release running in the cluster and the servers that are behind
 * it. Null when no server is behind, or when it cannot be told: a server that
 * does not answer says nothing, and a development build has no order.
 */
export function pendingUpdate(peers: ClusterPeer[]): { newest: string; behind: ClusterPeer[] } | null {
  const running = peers.filter((peer) => peer.state === 'leader' || peer.state === 'follower')
  if (running.some((peer) => peer.version && !parse(peer.version))) return null
  let newest: string | undefined
  for (const { version } of running) {
    const a = parse(version)
    const b = parse(newest)
    if (!a) continue
    const difference = b ? a[0] - b[0] || a[1] - b[1] || a[2] - b[2] : 1
    if (difference > 0) newest = version
  }
  if (!newest) return null
  // One that reports no version runs a release from before it was reported.
  const behind = running.filter((peer) => peer.version !== newest)
  return behind.length > 0 ? { newest, behind } : null
}
