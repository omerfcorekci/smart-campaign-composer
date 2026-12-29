import { expect, test } from 'vitest'
import { isFuture, toInputValue } from './time'

test('a time survives the way through a datetime-local input', () => {
  const time = new Date(2026, 11, 31, 9, 5)
  expect(toInputValue(time)).toBe('2026-12-31T09:05')
  expect(new Date(toInputValue(time)).getTime()).toBe(time.getTime())
})

test('knows what is still to come', () => {
  expect(isFuture(new Date(Date.now() + 60_000).toISOString())).toBe(true)
  expect(isFuture(new Date(Date.now() - 60_000).toISOString())).toBe(false)
  expect(isFuture(null)).toBe(false)
})
