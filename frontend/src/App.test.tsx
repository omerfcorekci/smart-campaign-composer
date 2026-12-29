import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { App } from '@/App'
import type { Segment } from './api'

const main: Segment = {
  name: 'main',
  rule: {
    any_of: [{ all_of: [{ type: 'city', operator: 'in', cities: ['İstanbul'] }] }],
    unsupported: ['yaşı 30 üstü'],
  },
  reach: { matched: 1256, sms: 870, email: 1001 },
}

const earlierBuyers: Segment = {
  name: 'earlier_buyers',
  rule: { any_of: [{ all_of: [{ type: 'abandoned_cart', period: 'all_time' }] }], unsupported: [] },
  reach: { matched: 42, sms: 30, email: 31 },
}

function renderApp(answers: { ready?: () => Response; preview?: () => Response; model?: string }) {
  const fetchMock = vi.fn(async (url: string, _init?: RequestInit) => {
    if (url === '/api/readyz') return (answers.ready ?? (() => new Response('{}')))()
    if (url === '/api/info') return Response.json({
        language_model: answers.model ?? 'mock',
        time_zone: 'Europe/Istanbul',
        local_time: '2026-12-30T02:10',
      })
    return answers.preview!()
  })
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <App />
    </QueryClientProvider>,
  )
  return fetchMock
}

function submitBrief(text: string) {
  fireEvent.change(screen.getByLabelText('Campaign brief'), { target: { value: text } })
  fireEvent.click(screen.getByRole('button', { name: 'Find audience' }))
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

test('shows when a backend dependency is down', async () => {
  renderApp({ ready: () => new Response('{}', { status: 503 }) })
  expect(await screen.findByText('Backend is unavailable')).toBeTruthy()
})

test('shows when the backend cannot be reached', async () => {
  renderApp({
    ready: () => {
      throw new TypeError('network error')
    },
  })
  expect(await screen.findByText('Backend is unavailable')).toBeTruthy()
})

test('shows the audience for a brief, then hides it when the brief changes', async () => {
  const fetchMock = renderApp({ preview: () => Response.json({ segments: [main] }) })
  submitBrief('İstanbul’daki kullanıcılar')

  expect(await screen.findByText('1,256')).toBeTruthy()
  expect(screen.getByText('Lives in İstanbul')).toBeTruthy()
  expect(screen.getByText('yaşı 30 üstü')).toBeTruthy()
  const request = fetchMock.mock.calls.find(([url]) => url === '/api/audience-previews')
  expect(JSON.parse(request![1]!.body as string)).toEqual({ brief: 'İstanbul’daki kullanıcılar' })

  fireEvent.change(screen.getByLabelText('Campaign brief'), { target: { value: 'Ankara' } })
  expect(screen.queryByText('1,256')).toBeNull()
})

test('shows groups with an "or" between them', async () => {
  const either: Segment = {
    ...main,
    rule: {
      any_of: [
        { all_of: [{ type: 'city', operator: 'in', cities: ['Ankara'] }] },
        { all_of: [{ type: 'abandoned_cart', period: 'all_time' }] },
      ],
      unsupported: [],
    },
  }
  renderApp({ preview: () => Response.json({ segments: [either] }) })
  submitBrief('Ankara’dakilere veya sepetini bırakanlara')
  expect(await screen.findByText('Users who match at least one of these groups')).toBeTruthy()
  expect(screen.getAllByText('or')).toHaveLength(1)
  expect(screen.getByText('Lives in Ankara')).toBeTruthy()
})

test('keeps earlier buyers apart until the marketer picks them', async () => {
  renderApp({ preview: () => Response.json({ segments: [main, earlierBuyers] }) })
  submitBrief('Sepetini terk edenler')

  const mainOption = await screen.findByRole<HTMLInputElement>('radio', { name: /Main audience/ })
  expect(mainOption.checked).toBe(true)
  expect(screen.getByText('870')).toBeTruthy()

  fireEvent.click(screen.getByRole('radio', { name: /Bought earlier/ }))
  expect(screen.queryByText('870')).toBeNull()
  expect(screen.getByText('30')).toBeTruthy()
})

test('shows the message from the API when the brief is rejected', async () => {
  renderApp({ preview: () => Response.json({ error: 'Describe the audience.' }, { status: 422 }) })
  submitBrief('Merhaba')
  expect((await screen.findByRole('alert')).textContent).toBe('Describe the audience.')
})

test('shows a general message when a proxy answers instead of the API', async () => {
  renderApp({ preview: () => new Response('<h1>502</h1>', { status: 502 }) })
  submitBrief('Merhaba')
  expect((await screen.findByRole('alert')).textContent).toContain('did not answer as expected')
})

test('says when a mock stands in for Claude', async () => {
  renderApp({})
  expect(await screen.findByText(/A mock model stands in for Claude/)).toBeTruthy()
  cleanup()

  const fetchMock = renderApp({ model: 'claude-opus-5-6' })
  await waitFor(() => expect(fetchMock.mock.calls.some(([url]) => url === '/api/info')).toBe(true))
  expect(screen.queryByText(/A mock model stands in for Claude/)).toBeNull()
})

test('cannot submit an empty brief', () => {
  renderApp({})
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Find audience' }).disabled).toBe(true)
})
