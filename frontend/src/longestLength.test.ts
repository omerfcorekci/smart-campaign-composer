import { expect, test } from 'vitest'
import { longestLength } from './longestLength'

test.each([
  ['Merhaba', 7],
  ['Merhaba {{first_name}}!', 17],
  ['{{first_name}}{{first_name}}', 16],
  ['{{unknown}}', 0],
  ['{{first_name}', 13],
  ['Şşğ 🎉', 5],
])('%s', (text, expected) => {
  expect(longestLength(text, { first_name: 8 })).toBe(expected)
})
