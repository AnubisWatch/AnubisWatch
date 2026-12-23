import { describe, expect, it } from 'vitest'
import type { AlertRule } from '../api/client'
import { describeRule, formatSeconds } from './alertConditions'

const rule = (fields: object) => fields as AlertRule

describe('describeRule', () => {
  it.each([
    [{ condition: 'downtime', consecutive: 1 }, 'Down on the first failed check'],
    [{ condition: 'downtime', consecutive: 3 }, 'Down for 3 checks in a row'],
    [{ condition: 'response_time', threshold: 2000 }, 'Response slower than 2000 ms'],
    [{ condition: 'error_rate', threshold: 20, duration: 300 }, '20% or more of checks fail within 5 min'],
    [{ condition: 'error_rate', threshold: 20, duration: 0 }, '20% or more of checks fail'],
    [{ condition: 'ssl_expiry', threshold: 14 }, 'Certificate expires in less than 14 days'],
    [{ condition: 'custom', conditions: [{ type: 'status_change', from: 'alive', to: 'dead' }] }, 'Status changes from up to down'],
    [{ condition: 'custom', conditions: [{ type: 'status_for', status: 'degraded' }] }, 'Status stays degraded'],
    [{ condition: 'custom', conditions: [{ type: 'recovery' }] }, 'Monitor recovers'],
    [{ condition: 'custom', conditions: [{ type: 'degraded' }] }, 'Monitor is degraded'],
    [{ condition: 'custom', conditions: [{ type: 'threshold', metric: 'status_code', operator: '>=', value: 500 }] }, 'status_code >= 500'],
    [{ condition: 'custom', conditions: [{ type: 'anomaly' }] }, 'Custom condition (anomaly)'],
    [{ condition: 'custom', conditions: [] }, 'No condition'],
    [{ condition: 'downtime', consecutive: 1, conditions: [{}, {}] }, 'Down on the first failed check, or 1 more condition'],
    [{ condition: 'downtime', consecutive: 1, conditions: [{}, {}, {}] }, 'Down on the first failed check, or 2 more conditions'],
  ])('%j', (fields, text) => {
    expect(describeRule(rule(fields))).toBe(text)
  })

  it('formats seconds in the largest whole unit', () => {
    expect([45, 90, 300, 7200, 172800].map(formatSeconds)).toEqual(['45 sec', '90 sec', '5 min', '2 h', '2 d'])
  })
})
