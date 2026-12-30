import { expect, it } from 'vitest'
import { buildSoulPayload, soulFormDataFromSoul } from './soulForm'
import type { Soul } from '../api/client'

function run(x: string) {
  const form = soulFormDataFromSoul({ type: 'heartbeat', agent: { cpu_percent: { for: x } } } as Soul)
  return buildSoulPayload(form).agent?.cpu_percent?.for
}

const cases = [
  ["60s","60s"],
  ["90s","90s"],
  ["30s","30s"],
  ["15s","15s"]
] as const

it.each(cases)("Rounding durations to whole minutes alters partial-minute sustained alerts (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
