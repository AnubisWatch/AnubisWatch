import { fireEvent, render } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { SoulProtocolFields } from './SoulProtocolFields'
import { defaultSoulFormData } from '../utils/soulForm'

it.each([
  ['heartbeat-grace', 3, 'heartbeatGrace'],
  ['agent-for', 1.5, 'agentForMinutes'],
  ['heartbeat-grace', 2.5, 'heartbeatGrace'],
  ['agent-for', 0.25, 'agentForMinutes'],
] as const)('accepts fractional settings for %s (%s)', (id, value, key) => {
  const change = vi.fn()
  const { container } = render(<SoulProtocolFields
    formData={{ ...defaultSoulFormData, type: 'heartbeat', agentEnabled: true, retries: 1, flapMode: 'enabled' }}
    setFormData={change}
  />)
  const input = container.querySelector<HTMLInputElement>('#' + id)!
  fireEvent.change(input, { target: { value: String(value) } })
  expect(input.checkValidity()).toBe(true)
  expect(change.mock.lastCall?.[0][key]).toBe(value)
})
