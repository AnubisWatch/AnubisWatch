import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Soul } from '../api/client'
import { buildSoulPayload, defaultSoulFormData, mergeSoulEdit, soulFormDataFromSoul, type SoulType } from '../utils/soulForm'
import { SoulCreateModal } from './SoulCreateModal'

const submitted = vi.fn()
const close = vi.fn()
function Form({ type }: { type: SoulType }) {
  const [data, setData] = useState({ ...defaultSoulFormData, type, name: 'Shop', target: 'shop.example:443' })
  return <SoulCreateModal open formData={data} formErrors={{}} loading={false} onClose={close} onErrorsChange={() => {}}
    onFormDataChange={setData} onSubmit={(e) => { e.preventDefault(); submitted(buildSoulPayload(data)) }} />
}
const create = () => fireEvent.click(screen.getByRole('button', { name: 'Create Monitor' }))
beforeEach(() => vi.resetAllMocks())

describe('valid status codes', () => {
  it.each(['200-299', '2xx', '200, 2xx', '20'])('does not quietly replace "%s"', (value) => {
    render(<Form type="http" />)
    fireEvent.change(screen.getByLabelText('Valid Status Codes'), { target: { value } })
    create()
    expect(submitted).not.toHaveBeenCalled()
  })
  it.each([['200', [200]], ['200, 204', [200, 204]], ['200 404,', [200, 404]], ['', [200]]])('accepts "%s"', (value, codes) => {
    render(<Form type="http" />)
    fireEvent.change(screen.getByLabelText('Valid Status Codes'), { target: { value } })
    create()
    expect(submitted.mock.calls[0][0].http.valid_status).toEqual(codes)
  })
})

describe('gRPC over TLS', () => {
  it('can be chosen; without it the check connects unencrypted', () => {
    render(<Form type="grpc" />)
    create()
    expect(submitted.mock.calls[0][0].grpc.tls).toBe(false)
    fireEvent.click(screen.getByLabelText('Connect with TLS'))
    create()
    expect(submitted.mock.calls[1][0].grpc.tls).toBe(true)
  })
  it('is shown and kept for a stored monitor', () => {
    const stored = { id: 's', name: 'n', type: 'grpc', target: 'a:443', enabled: true, grpc: { tls: true, insecure_skip_verify: true } } as Soul
    const form = soulFormDataFromSoul(stored)
    expect(mergeSoulEdit(stored, buildSoulPayload(form)).grpc).toMatchObject({ tls: true, insecure_skip_verify: true })
    expect(mergeSoulEdit(stored, buildSoulPayload({ ...form, grpcTLS: false })).grpc?.tls).toBe(false)
  })
})

it('works from the keyboard and names its fields', () => {
  render(<Form type="http" />)
  expect(screen.getByLabelText('Name')).toHaveFocus()
  expect(screen.getByLabelText('Interval (seconds)')).toHaveValue(60)
  expect(screen.getByLabelText('Timeout (seconds)')).toHaveValue(10)
  fireEvent.keyDown(document.activeElement!, { key: 'Escape' })
  expect(close).toHaveBeenCalledTimes(1)
})
