import { expect, it } from 'vitest'
import { soulFormDataFromSoul } from './soulForm'
import type { Soul } from '../api/client'

function run(x: string) {
  const form = soulFormDataFromSoul({ type: 'heartbeat', heartbeat: { grace: x }, retry_interval: x, flap_detection: { enabled: true, window: x } } as Soul)
  return [form.heartbeatGrace, form.retryInterval, form.flapWindowMinutes].join('/')
}

const cases = [
  ["60s","60/60/1"],
  ["0s","0/5/0"],
  ["0m0s","0/5/0"],
  ["","0/5/0"]
] as const

it.each(cases)("Zero duration defaults become an explicit one-second override (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
