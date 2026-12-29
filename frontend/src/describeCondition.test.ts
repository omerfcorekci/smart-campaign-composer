import { expect, test } from 'vitest'
import type { Condition } from './api'
import { describeCondition } from './describeCondition'

const cases: [Condition, string][] = [
  [{ type: 'all_users' }, 'All users'],
  [{ type: 'city', operator: 'in', cities: ['İstanbul', 'Ankara'] }, 'Lives in İstanbul or Ankara'],
  [{ type: 'city', operator: 'not_in', cities: ['İzmir'] }, 'Does not live in İzmir'],
  [
    { type: 'event_count', event: 'cart_add', operator: 'at_least', count: 1, period: 'last_days', days: 30 },
    'Added a product to the cart at least 1 time in the last 30 days',
  ],
  [
    { type: 'event_count', event: 'purchase', operator: 'at_most', count: 0, period: 'all_time' },
    'Did not buy anything at any time',
  ],
  [
    { type: 'event_count', event: 'purchase', operator: 'at_most', count: 2, period: 'last_days', days: 1 },
    'Bought something at most 2 times in the last day',
  ],
  [
    { type: 'purchase_total', operator: 'at_least', amount: 1500, period: 'last_days', days: 90 },
    'Spent at least TRY 1,500 in the last 90 days',
  ],
  [
    { type: 'abandoned_cart', period: 'last_days', days: 30 },
    'Has not bought anything since the last time they added a product to the cart in the last 30 days',
  ],
]

test.each(cases)('%j', (condition, expected) => {
  // Intl puts a non-breaking space after the currency code.
  expect(describeCondition(condition).replaceAll('\u00a0', ' ')).toBe(expected)
})
