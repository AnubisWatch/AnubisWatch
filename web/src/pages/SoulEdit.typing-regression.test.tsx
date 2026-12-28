import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { SoulEdit } from './SoulEdit'

const updateSoul = vi.hoisted(() => vi.fn())
const soul = vi.hoisted(() => ({ id: 's', name: 'Shop', type: 'http', target: 'https://shop.example', enabled: true, weight: 60, timeout: 10 }))
vi.mock('../api/hooks', () => ({ useSoul: () => ({ soul, loading: false, error: null, updateSoul }) }))

it('lets the interval and timeout be cleared and typed anew', async () => {
  updateSoul.mockResolvedValue({})
  render(<MemoryRouter initialEntries={['/souls/s/edit']}><Routes><Route path="/souls/:id/edit" element={<SoulEdit />} /></Routes></MemoryRouter>)
  for (const [stored, value] of [['60', '30'], ['10', '5']]) {
    const field = screen.getByDisplayValue(stored)
    fireEvent.change(field, { target: { value: '' } })
    // Filling the default in here turned a typed 30 into 6030.
    expect(field).toHaveValue(null)
    fireEvent.change(field, { target: { value } })
  }
  expect(screen.getByLabelText('Interval (seconds)')).toHaveValue(30)
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(updateSoul).toHaveBeenCalledWith(expect.objectContaining({ weight: 30, timeout: 5 })))
})
