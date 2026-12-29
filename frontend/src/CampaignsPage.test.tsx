import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { ApprovedCampaign, ChannelCounts } from './api'
import { CampaignsPage } from './CampaignsPage'
import { FakeEventSource } from './fakeEventSource'

const counts = (sent: number, pending = 0): ChannelCounts => ({ sent, pending, failed: 0, skipped: 0, canceled: 0 })
const variants = { a: { messages: 1, sent: 1 }, b: { messages: 0, sent: 0 } }
const campaigns: ApprovedCampaign[] = [
  { id: 8, brief: 'Yeni', approved_at: '2026-12-30T10:00:00Z', send_at: null, status: { sms: counts(1, 40), email: counts(2, 2), ...variants } },
  { id: 7, brief: 'Eski', approved_at: '2026-12-29T10:00:00Z', send_at: null, status: { sms: counts(1000), email: counts(500), ...variants } },
]

function renderPage(answer: () => Response, selectedId?: number) {
  vi.stubGlobal('fetch', async () => answer())
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <CampaignsPage selectedId={selectedId} />
    </QueryClientProvider>,
  )
}

beforeEach(() => FakeEventSource.install())
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

test('lists the campaigns and follows the newest one', async () => {
  renderPage(() => Response.json({ campaigns }))
  expect((await screen.findByRole('link', { name: /Yeni/ })).textContent).toContain('42 waiting')
  expect(screen.getByRole('link', { name: /Eski/ }).textContent).toContain('1,500 sent')
  expect(FakeEventSource.last.url).toBe('/api/campaigns/8/events')
})

test('marks a campaign that is still to come', async () => {
  const later = new Date(Date.now() + 86_400_000).toISOString()
  renderPage(() => Response.json({ campaigns: [{ ...campaigns[0], send_at: later }] }))
  expect((await screen.findByRole('link', { name: /Yeni/ })).textContent).toContain('scheduled for')
})

test('follows the campaign from the address', async () => {
  renderPage(() => Response.json({ campaigns }), 7)
  expect(await screen.findByRole('heading', { name: 'Delivery of campaign 7' })).toBeTruthy()
  expect(FakeEventSource.last.url).toBe('/api/campaigns/7/events')
})

test('says when there is nothing to show, or when loading fails', async () => {
  renderPage(() => Response.json({ campaigns: [] }))
  expect(await screen.findByText('No campaign has been approved yet.')).toBeTruthy()
  cleanup()
  renderPage(() => Response.json({ error: 'Something went wrong.' }, { status: 500 }))
  expect((await screen.findByRole('alert')).textContent).toBe('Something went wrong.')
})
