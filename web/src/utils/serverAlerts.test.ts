import { describe, expect, it } from 'vitest'
import type { AlertChannel, User } from '../api/client'
import { nobodyIsTold, ownsServers } from './serverAlerts'

const user = (workspace: string) => ({ id: 'u', workspace }) as User
const channel = (enabled: boolean, server_alerts?: boolean) => ({ enabled, server_alerts }) as AlertChannel
const loaded = (...channels: AlertChannel[]) => ({ channels, loading: false, error: null })

describe('server alerts', () => {
  it('belong to the default workspace', () => {
    expect(ownsServers(user('default'))).toBe(true)
    expect(ownsServers(user('customer'))).toBe(false)
  })

  it('knows whether anybody is told', () => {
    const me = user('default')
    expect(nobodyIsTold(me, loaded())).toBe(true)
    expect(nobodyIsTold(me, loaded(channel(true), channel(false, true)))).toBe(true)
    expect(nobodyIsTold(me, loaded(channel(true, true)))).toBe(false)
  })

  it('claims nothing it cannot know', () => {
    expect(nobodyIsTold(null, loaded())).toBe(false)
    expect(nobodyIsTold(user('customer'), loaded())).toBe(false)
    expect(nobodyIsTold(user('default'), { channels: [], loading: true })).toBe(false)
    expect(nobodyIsTold(user('default'), { channels: [], loading: false, error: 'x' })).toBe(false)
  })
})
