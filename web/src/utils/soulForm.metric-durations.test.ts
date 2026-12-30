import { expect, it } from 'vitest'
import { buildSoulPayload, mergeSoulEdit, soulFormDataFromSoul } from './soulForm'
import type { Soul } from '../api/client'

function run(x: string) {
  const original = { type: 'heartbeat', agent: { cpu_percent: { for: '60s' }, memory_percent: { for: x } } } as Soul
  const form = { ...soulFormDataFromSoul(original), name: 'changed' }
  return mergeSoulEdit(original, buildSoulPayload(form)).agent?.memory_percent?.for
}

const cases = [
  ["60s","60s"],
  ["180s","180s"],
  ["0s","0s"],
  ["90s","90s"]
] as const

it.each(cases)("Saving a name change replaces a distinct memory alert duration with the CPU duration (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
