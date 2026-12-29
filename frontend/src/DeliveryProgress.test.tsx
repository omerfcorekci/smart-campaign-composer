import { act, cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { DeliveryStatus } from './api'
import { DeliveryProgress } from './DeliveryProgress'
import { FakeEventSource } from './fakeEventSource'

const status = (pending: number): DeliveryStatus => ({
  sms: { pending, sent: 1500 - pending, failed: 2, skipped: 3 },
  email: { pending: 0, sent: 10, failed: 0, skipped: 0 },
})

const channel = (name: string) => within(screen.getByRole('region', { name: `${name} delivery` }))

beforeEach(() => FakeEventSource.install())
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('follows the delivery and stops when it is finished', () => {
  render(<DeliveryProgress campaignId={7} />)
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
  render(<DeliveryProgress campaignId={7} />)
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
  const view = render(<DeliveryProgress campaignId={7} />)
  act(() => FakeEventSource.last.fail(FakeEventSource.CLOSED))
  act(() => vi.advanceTimersByTime(3000))
  expect(FakeEventSource.all).toHaveLength(2)

  act(() => FakeEventSource.last.fail(FakeEventSource.CLOSED))
  view.unmount()
  act(() => vi.advanceTimersByTime(10_000))
  expect(FakeEventSource.all).toHaveLength(2)
})
