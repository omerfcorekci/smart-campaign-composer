import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { App } from '@/App'

function renderApp() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <App />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

test('shows that the backend is ready', async () => {
  vi.stubGlobal('fetch', async () => new Response('{}', { status: 200 }))
  renderApp()
  expect(await screen.findByText('Backend is ready')).toBeTruthy()
})

test('shows when a backend dependency is down', async () => {
  vi.stubGlobal('fetch', async () => new Response('{}', { status: 503 }))
  renderApp()
  expect(await screen.findByText('Backend is unavailable')).toBeTruthy()
})

test('shows when the backend cannot be reached', async () => {
  vi.stubGlobal('fetch', async () => {
    throw new TypeError('network error')
  })
  renderApp()
  expect(await screen.findByText('Backend is unavailable')).toBeTruthy()
})
