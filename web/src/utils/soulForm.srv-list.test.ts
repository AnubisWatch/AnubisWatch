import { expect, it } from 'vitest'
import { buildSoulPayload, defaultSoulFormData } from './soulForm'

function run(x: string) {
  const form = { ...defaultSoulFormData, type: 'dns' as const, dnsRecordType: 'SRV', dnsExpected: x }
  return buildSoulPayload(form).dns?.expected?.length
}

const cases = [
  ["a:80, b:80",2],
  ["a:80 (priority=10, weight=5)",1],
  ["a:80 (priority=10, weight=5), b:88",2],
  ["a:80 (priority=10, weight=5)\nb:80 (priority=0, weight=1)",2]
] as const

it.each(cases)("Comma splitting breaks the documented SRV answer format into separate records (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
