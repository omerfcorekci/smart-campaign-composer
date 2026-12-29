import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { DeliveryStatus } from './api'
import { DeliveryProgress } from './DeliveryProgress'
import { FakeEventSource } from './fakeEventSource'

const status = (pending: number): DeliveryStatus => ({
  sms: { pending, sent: 1500 - pending, failed: 2, skipped: 3, canceled: 0, checking: 0 },
  email: { pending: 0, sent: 10, failed: 0, skipped: 0, canceled: 0, checking: 0 },
  a: { messages: 1515, sent: 1510 - pending },
  b: { messages: 0, sent: 0 },
  scheduled: false,
})

const renderProgress = (sendAt: string | null = null) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <DeliveryProgress campaignId={7} sendAt={sendAt} />
    </QueryClientProvider>,
  )

const channel = (name: string) => within(screen.getByRole('region', { name: `${name} delivery` }))

beforeEach(() => {
  FakeEventSource.install()
  vi.stubGlobal('fetch', async () => Response.json({ language_model: 'mock', time_zone: 'Europe/Istanbul', local_time: '2026-12-30T02:10' }))
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('follows the delivery and stops when it is finished', () => {
  renderProgress()
  expect(FakeEventSource.last.url).toBe('/api/campaigns/7/events')

  act(() => FakeEventSource.last.send(status(500)))
  expect(channel('SMS').getByText('1,005 of 1,505 finished')).toBeTruthy()
  expect(channel('SMS').getByRole('img', { name: '1000 sent, 3 skipped, 2 failed, 500 waiting' })).toBeTruthy()
  expect(FakeEventSource.last.readyState).toBe(1)

  act(() => FakeEventSource.last.send(status(0)))
  expect(channel('SMS').getByText('1,505 of 1,505 finished')).toBeTruthy()
  expect(FakeEventSource.last.readyState).toBe(FakeEventSource.CLOSED)
})

test('keeps the last numbers while the browser reconnects', () => {
  renderProgress()
  act(() => FakeEventSource.last.send(status(500)))
  act(() => FakeEventSource.last.fail(0))
  expect(screen.getByText(/Connection lost/)).toBeTruthy()
  expect(channel('SMS').getByText('1,005 of 1,505 finished')).toBeTruthy()

  act(() => FakeEventSource.last.send(status(400)))
  expect(screen.queryByText(/Connection lost/)).toBeNull()
  expect(FakeEventSource.all).toHaveLength(1)
})

test('connects again when the browser gives up', () => {
  vi.useFakeTimers()
  const view = renderProgress()
  act(() => FakeEventSource.last.fail(FakeEventSource.CLOSED))
  act(() => vi.advanceTimersByTime(3000))
  expect(FakeEventSource.all).toHaveLength(2)

  act(() => FakeEventSource.last.fail(FakeEventSource.CLOSED))
  view.unmount()
  act(() => vi.advanceTimersByTime(10_000))
  expect(FakeEventSource.all).toHaveLength(2)
})

test('stops what is not sent yet, after a question', async () => {
  const fetchMock = vi.fn(async (_url: string, init?: RequestInit) =>
    Response.json(init?.method === 'POST' ? { canceled: 495, checking: 5 } : { language_model: 'mock', time_zone: 'Europe/Istanbul', local_time: '2026-12-30T02:10' }),
  )
  const cancellations = () => fetchMock.mock.calls.filter(([url]) => url === '/api/campaigns/7/cancellation')
  const confirm = vi.fn(() => false)
  vi.stubGlobal('fetch', fetchMock)
  vi.stubGlobal('confirm', confirm)
  renderProgress()
  act(() => FakeEventSource.last.send(status(500)))

  fireEvent.click(screen.getByRole('button', { name: 'Stop sending' }))
  expect(cancellations()).toHaveLength(0)
  confirm.mockReturnValue(true)
  fireEvent.click(screen.getByRole('button', { name: 'Stop sending' }))
  await waitFor(() => expect(cancellations()).toHaveLength(1))

  const stopped = status(0)
  act(() => FakeEventSource.last.send({ ...stopped, sms: { ...stopped.sms, sent: 1000, canceled: 495, checking: 5 } }))
  expect(channel('SMS').getByText('Checking')).toBeTruthy()
  expect(FakeEventSource.last.readyState).toBe(1) // five answers are still to come

  act(() => FakeEventSource.last.send({ ...stopped, sms: { ...stopped.sms, sent: 1003, canceled: 497 } }))
  expect(channel('SMS').queryByText('Checking')).toBeNull()
  expect(FakeEventSource.last.readyState).toBe(FakeEventSource.CLOSED)
  expect(channel('SMS').getByText('Canceled')).toBeTruthy()
  expect(channel('Email').queryByText('Canceled')).toBeNull()
  expect(screen.queryByRole('button')).toBeNull()
})

test('shows when a campaign is scheduled, by the server clock', async () => {
  // On this computer the send time is long over. The server knows better.
  renderProgress('2020-01-02T06:00:00Z')
  act(() => FakeEventSource.last.send({ ...status(500), scheduled: true }))
  expect(await screen.findByText(/Scheduled for Jan 2, 2020, 9:00\sAM/)).toBeTruthy()
  expect(screen.getByRole('button', { name: 'Cancel campaign' })).toBeTruthy()

  act(() => FakeEventSource.last.send(status(400)))
  expect(screen.queryByText(/Scheduled for/)).toBeNull()
  expect(screen.getByRole('button', { name: 'Stop sending' })).toBeTruthy()
})

test('compares the two versions of an A/B test, and only then', () => {
  renderProgress()
  act(() => FakeEventSource.last.send(status(0)))
  expect(screen.queryByRole('region', { name: 'A/B test' })).toBeNull()

  act(() => FakeEventSource.last.send({ ...status(0), a: { messages: 760, sent: 755 }, b: { messages: 755, sent: 750 } }))
  const test = screen.getByRole('region', { name: 'A/B test' })
  expect(test.textContent).toContain('Version A: 755 of 760 messages sent')
  expect(test.textContent).toContain('Version B: 750 of 755 messages sent')
})
