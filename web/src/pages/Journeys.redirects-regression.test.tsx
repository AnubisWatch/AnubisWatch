import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { Journeys } from './Journeys'

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('../api/client', () => ({ api: mocks }))
beforeEach(() => { vi.resetAllMocks(); mocks.get.mockResolvedValue([]); mocks.post.mockResolvedValue({}) })

const open = async () => {
  render(<Journeys />)
  fireEvent.click(await screen.findByRole('button', { name: 'Create First Journey' }))
  return within(screen.getByRole('dialog'))
}

it('lets a step follow redirects, which the server does only when told', async () => {
  const d = await open()
  fireEvent.change(d.getByLabelText('Name'), { target: { value: 'Shop' } })
  for (const n of [1, 2]) {
    fireEvent.click(d.getByRole('button', { name: 'Add Step' }))
    fireEvent.change(d.getByLabelText(`Step ${n} target`), { target: { value: 'https://shop.example' } })
  }
  fireEvent.click(d.getByLabelText('Step 2 follow redirects'))
  fireEvent.click(d.getByRole('button', { name: 'Create Journey' }))
  await waitFor(() => expect(mocks.post).toHaveBeenCalled())
  const { steps } = mocks.post.mock.calls[0][1]
  expect(steps.map((s: { http: { follow_redirects?: boolean } }) => s.http.follow_redirects)).toEqual([false, true])
})

it('lets the times be cleared and typed anew', async () => {
  const d = await open()
  fireEvent.click(d.getByRole('button', { name: 'Add Step' }))
  fireEvent.change(d.getByLabelText('Name'), { target: { value: 'Shop' } })
  fireEvent.change(d.getByLabelText('Step 1 target'), { target: { value: 'https://shop.example' } })
  for (const label of ['Interval (s)', 'Timeout (s)', 'Step 1 timeout in seconds']) {
    fireEvent.change(d.getByLabelText(label), { target: { value: '' } })
    expect(d.getByLabelText(label)).toHaveValue(null)
  }
  fireEvent.change(d.getByLabelText('Interval (s)'), { target: { value: '30' } })
  fireEvent.click(d.getByRole('button', { name: 'Create Journey' }))
  await waitFor(() => expect(mocks.post).toHaveBeenCalled())
  // A field left empty means its default.
  expect(mocks.post.mock.calls[0][1]).toMatchObject({ weight: 30, timeout: 30, steps: [{ timeout: 10 }] })
})
