import { expect, it } from 'vitest'
import { describeRule } from './alertConditions'
import type { AlertRule } from '../api/client'

function run(x: number) {
  return describeRule({ condition: 'custom', conditions: [{ type: 'threshold', metric: 'latency', operator: '>', value: x, threshold: 25 }] } as AlertRule)
}

const cases = [
  [50,"latency > 50"],
  [0,"latency > 25"],
  [100,"latency > 100"],
  [1,"latency > 1"]
] as const

it.each(cases)("A zero value masks the fallback threshold actually used by the alert evaluator (%s)", (input, expected) => {
  expect(run(input)).toBe(expected)
})
