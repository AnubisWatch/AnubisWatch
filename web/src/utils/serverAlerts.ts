import type { AlertChannel, User } from '../api/client'

/** The servers belong to whoever runs them, which is the default workspace. */
export function ownsServers(user: User | null | undefined): boolean {
  return !user?.workspace || user.workspace === 'default'
}

/** Whether no channel would report a server problem. False while it cannot be told. */
export function nobodyIsTold(
  user: User | null | undefined,
  { channels, loading, error }: { channels: AlertChannel[]; loading: boolean; error?: string | null }
): boolean {
  return Boolean(user) && ownsServers(user) && !loading && !error && !channels.some((c) => c.enabled && c.server_alerts)
}
