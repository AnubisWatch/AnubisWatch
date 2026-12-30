import { afterEach, expect, it } from 'vitest'
import { displayUtcOffset, fromDateTimeInput, setDisplayTimeZone, toDateTimeInput, zonedParts } from './date'

afterEach(() => { setDisplayTimeZone('') })

it.each([
  ['Asia/Kolkata', '2030-01-01T00:00:00.000Z', '2030-01-01T05:30', 330],
  ['America/New_York', '2030-07-01T03:00:00.000Z', '2030-06-30T23:00', -240],
  ['Europe/Berlin', '2030-01-01T23:00:00.000Z', '2030-01-02T00:00', 60],
  // One hour before and after both clock changes of 2030 (Mar 31, Oct 27).
  ['Europe/Berlin', '2030-03-31T00:00:00.000Z', '2030-03-31T01:00', 60],
  ['Europe/Berlin', '2030-03-31T01:00:00.000Z', '2030-03-31T03:00', 120],
  ['Europe/Berlin', '2030-10-26T23:00:00.000Z', '2030-10-27T01:00', 120],
  ['Europe/Berlin', '2030-10-27T02:00:00.000Z', '2030-10-27T03:00', 60],
])('%s: %s is %s', (zone, iso, wall, offset) => {
  setDisplayTimeZone(zone)
  expect(toDateTimeInput(iso)).toBe(wall)
  expect(fromDateTimeInput(wall).toISOString()).toBe(iso)
  expect(displayUtcOffset(Date.parse(iso))).toBe(offset)
})

it('gives the weekday of the display time zone', () => {
  setDisplayTimeZone('Asia/Tokyo')
  expect(zonedParts('2030-01-01T20:00:00Z')).toEqual({ year: 2030, month: 1, day: 2, hour: 5, minute: 0, weekday: 3 })
})

it('gives nothing for an invalid value', () => {
  setDisplayTimeZone('Asia/Tokyo')
  expect(toDateTimeInput('nonsense')).toBe('')
  expect(Number.isNaN(fromDateTimeInput('').getTime())).toBe(true)
})
