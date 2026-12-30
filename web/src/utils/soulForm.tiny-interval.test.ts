import { expect, it } from 'vitest'
import { buildSoulPayload, soulFormDataFromSoul } from './soulForm'
import type { Soul } from '../api/client'

function run(x: string) {
  const form = soulFormDataFromSoul({ type: 'icmp', icmp: { interval: x } } as Soul)
  return buildSoulPayload(form).icmp?.interval
}

const cases = [
  ["1s","1s"],
  ["1ns","1ns"],
  ["500ns","500ns"],
  ["250µs","0.00025s"]
] as const

it.each(cases)("Tiny ICMP intervals serialize in exponent notation rejected by Go duration parsing (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
