import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it } from 'vitest'
import { SoulProtocolFields } from './SoulProtocolFields'
import { defaultSoulFormData, type SoulFormData } from '../utils/soulForm'

let latest: SoulFormData = defaultSoulFormData

function Harness({ initial }: { initial: SoulFormData }) {
  const [data, setData] = useState(initial)
  // Record every change from the event handler, not during render.
  const update = (next: SoulFormData) => {
    latest = next
    setData(next)
  }
  return <SoulProtocolFields formData={data} setFormData={update} />
}

describe('SoulProtocolFields host agent section', () => {
  afterEach(cleanup)

  it('reveals the thresholds only once the host agent box is ticked', () => {
    render(<Harness initial={{ ...defaultSoulFormData, type: 'heartbeat' }} />)
    expect(screen.queryByTestId('agent-thresholds')).not.toBeInTheDocument()

    fireEvent.click(screen.getByLabelText(/Watch this server's CPU, memory and disk/))
    expect(screen.getByTestId('agent-thresholds')).toBeInTheDocument()
    expect(latest.agentEnabled).toBe(true)
    expect(screen.getByLabelText('CPU crit percent')).toHaveValue(98)
    expect(screen.getByLabelText('Disk (each mount) warn percent')).toHaveValue(85)
  })

  it('writes edits into the form data', () => {
    render(<Harness initial={{ ...defaultSoulFormData, type: 'heartbeat', agentEnabled: true }} />)
    fireEvent.change(screen.getByLabelText('Memory warn percent'), { target: { value: '75' } })
    fireEvent.change(screen.getByLabelText(/must stay over a level for/), { target: { value: '15' } })
    expect(latest.agentMemoryWarn).toBe(75)
    expect(latest.agentForMinutes).toBe(15)
  })

  it('is absent for other soul types', () => {
    render(<Harness initial={{ ...defaultSoulFormData, type: 'http' }} />)
    expect(screen.queryByLabelText(/host agent/)).not.toBeInTheDocument()
  })
})
