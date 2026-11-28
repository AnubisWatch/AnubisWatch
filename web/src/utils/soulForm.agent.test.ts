import { describe, expect, it } from 'vitest'
import type { Soul } from '../api/client'
import {
  buildSoulPayload,
  defaultSoulFormData,
  mergeSoulEdit,
  nextSoulFormDataForType,
  soulFormDataFromSoul,
} from './soulForm'

const hostForm = () => ({
  ...nextSoulFormDataForType({ ...defaultSoulFormData, name: 'web-01' }, 'heartbeat'),
  weight: 15,
  agentEnabled: true,
})

describe('host agent soul form', () => {
  it('sends the thresholds with CPU and memory sharing the sustained duration', () => {
    const payload = buildSoulPayload(hostForm())
    expect(payload.type).toBe('heartbeat')
    expect(payload.agent).toEqual({
      cpu_percent: { warn: 85, crit: 98, for: '300s' },
      memory_percent: { warn: 90, crit: 97, for: '300s' },
      disk_percent: { warn: 85, crit: 95 },
    })
  })

  it('sends no agent block when the box is unticked, and never for other types', () => {
    expect(buildSoulPayload({ ...hostForm(), agentEnabled: false }).agent).toBeUndefined()
    const http = { ...defaultSoulFormData, name: 'site', target: 'https://example.com', agentEnabled: true }
    expect(buildSoulPayload(http).agent).toBeUndefined()
  })

  it('keeps zeros (a level switched off) and clamps nonsense to 0-100', () => {
    const payload = buildSoulPayload({ ...hostForm(), agentCpuWarn: 0, agentDiskCrit: 250, agentMemoryWarn: -5, agentForMinutes: -3 })
    expect(payload.agent?.cpu_percent).toEqual({ warn: 0, crit: 98, for: '0s' })
    expect(payload.agent?.disk_percent).toEqual({ warn: 85, crit: 100 })
    expect(payload.agent?.memory_percent?.warn).toBe(0)
  })

  it('reads an existing agent soul back into the form, and a plain soul keeps the defaults', () => {
    const soul = {
      id: 's1', name: 'web-01', type: 'heartbeat', target: '', enabled: true, weight: 15, timeout: 10,
      heartbeat: { token: '[REDACTED]' },
      agent: { cpu_percent: { warn: 70, crit: 90, for: '10m0s' }, disk_percent: { crit: 99 } },
    } as Soul
    const form = soulFormDataFromSoul(soul)
    expect(form).toMatchObject({
      agentEnabled: true, agentCpuWarn: 70, agentCpuCrit: 90, agentForMinutes: 10,
      agentMemoryWarn: 0, agentMemoryCrit: 0, agentDiskWarn: 0, agentDiskCrit: 99,
    })
    const plain = soulFormDataFromSoul({ ...soul, agent: undefined })
    expect(plain.agentEnabled).toBe(false)
    expect(plain.agentCpuCrit).toBe(98)
  })

  it('turning the agent off on edit removes the stored block instead of restoring it', () => {
    const soul = {
      id: 's1', name: 'web-01', type: 'heartbeat', target: '', enabled: true, weight: 15, timeout: 10,
      heartbeat: { token: '[REDACTED]' },
      agent: { cpu_percent: { warn: 70, crit: 90 } },
    } as Soul
    const off = mergeSoulEdit(soul, buildSoulPayload({ ...soulFormDataFromSoul(soul), agentEnabled: false }))
    expect(off).not.toHaveProperty('agent')
    expect(off.heartbeat).toEqual({ token: '[REDACTED]' })
  })

  it('an edit keeps a disk "for" that only the API can set, and lets the form override the rest', () => {
    const soul = {
      id: 's1', name: 'web-01', type: 'heartbeat', target: '', enabled: true, weight: 15, timeout: 10,
      heartbeat: { token: '[REDACTED]' },
      agent: { disk_percent: { warn: 80, crit: 95, for: '30m0s' }, cpu_percent: { warn: 70, crit: 90, for: '1m0s' } },
    } as Soul
    const merged = mergeSoulEdit(soul, buildSoulPayload({ ...soulFormDataFromSoul(soul), agentDiskCrit: 97, agentCpuWarn: 0 }))
    expect(merged.agent?.disk_percent).toEqual({ warn: 80, crit: 97, for: '30m0s' })
    expect(merged.agent?.cpu_percent).toEqual({ warn: 0, crit: 90, for: '60s' })
  })
})
