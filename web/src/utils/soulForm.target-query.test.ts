import { expect, it } from 'vitest'
import { completeTarget } from './soulForm'

function run(x: string) {
  return completeTarget('http', x)
}

const cases = [
  ["host.test","https://host.test"],
  ["host.test/?to=https://other.test","https://host.test/?to=https://other.test"],
  ["http://a.test","http://a.test"],
  ["https://a.test/?x=http://b.test","https://a.test/?x=http://b.test"]
] as const

it.each(cases)("A URL in the query string suppresses the missing scheme on the actual target (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
