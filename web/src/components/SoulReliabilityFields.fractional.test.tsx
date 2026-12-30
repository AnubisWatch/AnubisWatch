import { fireEvent, render } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { SoulReliabilityFields } from './SoulReliabilityFields'
import { defaultSoulFormData } from '../utils/soulForm'

it.each([
  ['soul-retry-interval', 2, 'retryInterval'],
  ['soul-retry-interval', 0.5, 'retryInterval'],
  ['soul-flap-window', 0.5, 'flapWindowMinutes'],
  ['soul-retry-interval', 0.1, 'retryInterval'],
] as const)('accepts fractional settings for %s (%s)', (id, value, key) => {
  const change = vi.fn()
  const { container } = render(<SoulReliabilityFields
    formData={{ ...defaultSoulFormData, type: 'http', agentEnabled: true, retries: 1, flapMode: 'enabled' }}
    setFormData={change}
  />)
  const input = container.querySelector<HTMLInputElement>('#' + id)!
  fireEvent.change(input, { target: { value: String(value) } })
  expect(input.checkValidity()).toBe(true)
  expect(change.mock.lastCall?.[0][key]).toBe(value)
})
