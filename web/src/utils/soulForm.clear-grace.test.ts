import { expect, it } from 'vitest'
import { buildSoulPayload, mergeSoulEdit, soulFormDataFromSoul } from './soulForm'
import type { Soul } from '../api/client'

function run(x: number) {
  const original = { type: 'heartbeat', heartbeat: { grace: '10s' } } as Soul
  const form = { ...soulFormDataFromSoul(original), heartbeatGrace: x }
  return mergeSoulEdit(original, buildSoulPayload(form)).heartbeat?.grace ?? ''
}

const cases = [
  [30,"30s"],
  [0,""],
  [10,"10s"],
  [90,"90s"]
] as const

it.each(cases)("Clearing grace retains an old override on save (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
