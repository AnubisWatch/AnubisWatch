import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import type { Soul } from '../api/client'
import { buildSoulPayload, defaultSoulFormData, soulFormDataFromSoul } from '../utils/soulForm'
import { SoulProtocolFields } from './SoulProtocolFields'

function Form() {
  const [formData, setFormData] = useState(defaultSoulFormData)
  return <SoulProtocolFields formData={formData} setFormData={setFormData} />
}

describe('following redirects', () => {
  it('is on for a new monitor and explains both choices', () => {
    render(<Form />)
    const box = screen.getByRole('checkbox', { name: 'Follow redirects' })
    expect(box).toBeChecked()
    expect(screen.queryByRole('alert')).toBeNull()

    fireEvent.change(screen.getByLabelText('Valid Status Codes'), { target: { value: '200, 301' } })
    expect(screen.getByRole('alert')).toHaveTextContent('Turn off')

    fireEvent.click(box)
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByText(/Only the first answer is checked/)).toBeInTheDocument()
  })

  it('sends the choice and shows what a stored monitor does', () => {
    expect(buildSoulPayload(defaultSoulFormData).http?.follow_redirects).toBe(true)
    const stored = (http?: Soul['http'], type: Soul['type'] = 'http') =>
      soulFormDataFromSoul({ id: 's', name: 's', type, target: 'x', http } as Soul).httpFollowRedirects
    expect(stored({ method: 'GET' })).toBe(false)
    expect(stored({ method: 'GET', follow_redirects: true })).toBe(true)
    expect(stored(undefined)).toBe(false)
    expect(stored(undefined, 'tcp')).toBe(true)
  })
})
