/**
 * Counts the characters of a text for the person with the longest values. The
 * backend counts the same way and has the final say.
 */
export function longestLength(text: string, longestValues: Record<string, number>): number {
  const filled = text.replace(/\{\{([a-z_]+)\}\}/g, (_, name: string) => 'x'.repeat(longestValues[name] ?? 0))
  return [...filled].length
}
