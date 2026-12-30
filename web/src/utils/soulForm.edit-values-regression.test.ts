import { expect, it } from 'vitest'
import type { Soul } from '../api/client'
import { buildSoulPayload, mergeSoulEdit, soulFormDataFromSoul } from './soulForm'

const soul = (extra: object) => ({ id: 's', name: 'n', type: 'dns', target: 'example.com', enabled: true, weight: 60, timeout: 10, ...extra }) as Soul

const saved = (stored: Soul, change: object = {}) => mergeSoulEdit(stored, buildSoulPayload({ ...soulFormDataFromSoul(stored), ...change }))

it('keeps an expected DNS value that contains a comma', () => {
  const expected = ['v=DMARC1; p=none; rua=mailto:a@x.co,mailto:b@x.co']
  const stored = soul({ dns: { record_type: 'TXT', expected } })
  expect(saved(stored, { name: 'renamed' }).dns?.expected).toEqual(expected)
  expect(saved(stored, { dnsExpected: '1.1.1.1, 2.2.2.2' }).dns?.expected).toEqual(['1.1.1.1', '2.2.2.2'])
})

it('shows the time limits in force for a monitor stored without them', () => {
  // The server stores "0s" for a monitor added without them and uses 60 s and 10 s.
  expect(soulFormDataFromSoul(soul({ weight: 0, timeout: 0 }))).toMatchObject({ weight: 60, timeout: 10 })
  expect(soulFormDataFromSoul(soul({ weight: 30, timeout: 5 }))).toMatchObject({ weight: 30, timeout: 5 })
})
