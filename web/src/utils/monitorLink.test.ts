import { expect, it } from 'vitest'
import { monitorLink } from './monitorLink'

it('leads to the journeys page for a journey, else to the monitor', () => {
  expect(monitorLink({ soul_id: 'j', soul_type: 'journey' })).toBe('/journeys')
  expect(monitorLink({ soul_id: 's', soul_type: 'http' })).toBe('/souls/s')
  expect(monitorLink({ soul_id: 'old' })).toBe('/souls/old')
})
