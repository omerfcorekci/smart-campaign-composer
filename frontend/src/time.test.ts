import { expect, test } from 'vitest'
import { cityOf, formatTime, formatWallClock } from './time'

test('shows a moment in the time zone of the server', () => {
  expect(formatTime('2027-01-02T06:00:00Z', 'Europe/Istanbul')).toMatch(/^Jan 2, 2027, 9:00\sAM$/)
  expect(formatTime('2027-01-02T06:00:00Z', undefined)).toBe('…')
})

test('shows a wall clock time as it is', () => {
  expect(formatWallClock('2027-01-02T09:00')).toMatch(/^Jan 2, 2027, 9:00\sAM$/)
})

test('names a time zone by its city', () => {
  expect(cityOf('Europe/Istanbul')).toBe('Istanbul')
  expect(cityOf('America/New_York')).toBe('New York')
})
