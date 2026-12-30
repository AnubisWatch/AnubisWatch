import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { Login } from './Login'

const api = vi.hoisted(() => ({ get: vi.fn().mockResolvedValue(null), post: vi.fn() }))
vi.mock('../api/client', () => ({ api }))
const show = (path: string) => render(<MemoryRouter initialEntries={[path]}><Login /></MemoryRouter>)

// Changing the password signs the user out everywhere, without a word.
it('explains the sign-in after a password change', () => {
  show('/login?password_changed=1')
  expect(screen.getByRole('status')).toHaveTextContent('Password changed. Sign in with the new one.')
})

it('says nothing on a plain visit', () => {
  show('/login')
  expect(screen.queryByRole('status')).toBeNull()
  expect(screen.queryByRole('alert')).toBeNull()
})

it('announces a refused sign-in', async () => {
  api.post.mockRejectedValue(new Error('invalid credentials'))
  show('/login')
  fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'a@example.test' } })
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'x' } })
  fireEvent.submit(screen.getByLabelText('Email').closest('form')!)
  expect(await screen.findByRole('alert')).toHaveTextContent('invalid credentials')
})
