import { beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Journeys } from './Journeys'

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('../api/client', () => ({ api: mocks }))

beforeEach(() => {
  vi.clearAllMocks()
  mocks.get.mockResolvedValue([])
  mocks.post.mockResolvedValue({})
  mocks.put.mockResolvedValue({})
})

const type = (el: HTMLElement, value: string) => fireEvent.change(el, { target: { value } })

// The page promises "signing in and placing an order", but the form had no
// method, headers, body or saved values, and no field for the JSON path.
it('builds a sign-in journey entirely in the form', async () => {
  render(<Journeys />)
  fireEvent.click(await screen.findByRole('button', { name: 'Create First Journey' }))
  const d = within(screen.getByRole('dialog'))
  type(d.getByLabelText('Name'), 'Sign in')

  fireEvent.click(d.getByRole('button', { name: 'Add Step' }))
  type(d.getByLabelText('Step 1 target'), 'https://shop.example/login')
  expect(d.queryByLabelText('Step 1 request body')).not.toBeInTheDocument()
  type(d.getByLabelText('Step 1 method'), 'POST')
  type(d.getByLabelText('Step 1 request body'), '{"user":"a"}')
  fireEvent.click(d.getByText('+ Header'))
  type(d.getByLabelText('Step 1 header 1 name'), 'Content-Type')
  type(d.getByLabelText('Step 1 header 1 value'), 'application/json')
  fireEvent.click(d.getByText('+ Value'))
  type(d.getByLabelText('Step 1 value 1 name'), 'token')
  expect(d.getByText('${token}')).toBeInTheDocument()

  const save = () => fireEvent.click(d.getByRole('button', { name: 'Create Journey' }))
  save()
  expect(d.getByRole('alert')).toHaveTextContent('Step 1: enter where token is found')
  type(d.getByLabelText('Step 1 value 1 location'), 'data.token')

  fireEvent.click(d.getByRole('button', { name: 'Add Step' }))
  save()
  expect(d.getByRole('alert')).toHaveTextContent('Step 2 needs a target')
  type(d.getByLabelText('Step 2 target'), 'https://shop.example/me')
  fireEvent.click(d.getAllByText('+ Header')[1])
  type(d.getByLabelText('Step 2 header 1 name'), 'Authorization')
  type(d.getByLabelText('Step 2 header 1 value'), 'Bearer ${token}')
  type(d.getByLabelText('Step 2 assertion 1 type'), 'json_path')
  save()
  expect(d.getByRole('alert')).toHaveTextContent('Step 2: enter which JSON value')
  type(d.getByLabelText('Step 2 assertion 1 JSON path'), 'name')
  type(d.getByLabelText('Step 2 assertion 1 expected value'), 'Ali')
  expect(mocks.post).not.toHaveBeenCalled()
  save()

  await waitFor(() => expect(mocks.post).toHaveBeenCalled())
  const { steps } = mocks.post.mock.calls[0][1]
  expect(steps[0]).toMatchObject({
    name: 'Step 1',
    http: { method: 'POST', body: '{"user":"a"}', headers: { 'Content-Type': 'application/json' } },
    extract: { token: { from: 'body', path: 'data.token' } },
  })
  expect(steps[1]).toMatchObject({
    http: { method: 'GET', headers: { Authorization: 'Bearer ${token}' } },
    assertions: [{ type: 'json_path', target: 'name', operator: 'equals', expected: 'Ali' }],
  })
})

const stored = {
  id: 'j1', name: 'Flow', enabled: true, weight: 60, timeout: 30, step_count: 1, last_status: 'failed',
  avg_duration: 12, success_rate: 0, variables: { password: '[REDACTED]' },
  steps: [{ name: 'Login', type: 'http', target: 'https://shop.example/login', timeout: 10,
    http: { method: 'POST', headers: { A: '1', B: '2' }, body: '[REDACTED]', follow_redirects: true },
    extract: { token: { from: 'header', path: 'X-T', regex: '(.+)' }, old: { from: 'body', path: 'x' } },
    assertions: [{ type: 'body_contains', operator: 'equals', expected: 'ok' }] }],
}

it('removes a header and a saved value and keeps the rest of the step', async () => {
  mocks.get.mockResolvedValue([stored])
  render(<Journeys />)
  fireEvent.click(await screen.findByRole('button', { name: 'Edit journey Flow' }))
  const d = within(screen.getByRole('dialog'))
  fireEvent.click(d.getByRole('button', { name: 'Remove header 1' }))
  fireEvent.click(d.getByRole('button', { name: 'Remove value 2' }))
  type(d.getByLabelText('Step 1 value 1 source'), 'cookie')
  type(d.getByLabelText('Step 1 assertion 1 comparison'), 'not_contains')
  fireEvent.click(d.getByRole('button', { name: 'Save Journey' }))
  await waitFor(() => expect(mocks.put).toHaveBeenCalled())
  const [step] = mocks.put.mock.calls[0][1].steps
  expect(step.http).toEqual({ method: 'POST', headers: { B: '2' }, body: '[REDACTED]', follow_redirects: true })
  expect(step.extract).toEqual({ token: { from: 'cookie', path: 'X-T', regex: '(.+)' } })
  expect(step.assertions[0]).toMatchObject({ type: 'body_contains', operator: 'not_contains', expected: 'ok' })
})

// The switch sent only {enabled}; the server refused it and nothing was shown.
it('sends the whole journey when switching it off, and shows a failure', async () => {
  vi.spyOn(window, 'alert').mockImplementation(() => {})
  mocks.get.mockResolvedValue([stored])
  mocks.put.mockRejectedValueOnce(new Error('nope'))
  render(<Journeys />)
  fireEvent.click(await screen.findByRole('button', { name: 'Disable journey Flow' }))
  await waitFor(() => expect(window.alert).toHaveBeenCalledWith('Failed to disable journey: nope'))
  expect(mocks.put).toHaveBeenCalledWith('/journeys/j1', { ...stored, enabled: false })
})

it('says in the run history why a step failed', async () => {
  mocks.get.mockImplementation((url: string) => Promise.resolve(url.endsWith('/runs')
    ? [{ id: 'r', status: 'dead', started_at: 1, duration: 5, steps: [
        { name: 'Login', step_index: 0, status: 'alive', duration: 1, message: 'HTTP 200 in 1ms' },
        { name: 'Me', step_index: 1, status: 'dead', duration: 1, message: 'expected status code equals 200, got 401' }] }]
    : [stored]))
  render(<Journeys />)
  fireEvent.click(await screen.findByRole('button', { name: 'View run history for Flow' }))
  expect(await screen.findByText('expected status code equals 200, got 401')).toBeInTheDocument()
  expect(screen.queryByText('HTTP 200 in 1ms')).not.toBeInTheDocument()
})
