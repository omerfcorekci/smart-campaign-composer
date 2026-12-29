type Period = { period: 'all_time' } | { period: 'last_days'; days: number }
type Threshold = 'at_least' | 'at_most'

export type Condition =
  | { type: 'all_users' }
  | { type: 'city'; operator: 'in' | 'not_in'; cities: string[] }
  | ({ type: 'event_count'; event: 'cart_add' | 'purchase'; operator: Threshold; count: number } & Period)
  | ({ type: 'purchase_total'; operator: Threshold; amount: number } & Period)
  | ({ type: 'abandoned_cart' } & Period)

export type Rule = { conditions: Condition[]; unsupported: string[] }

export type Segment = {
  name: 'main' | 'earlier_buyers'
  rule: Rule
  reach: { matched: number; sms: number; email: number }
}

export async function fetchReadiness(): Promise<boolean> {
  const response = await fetch('/api/readyz')
  return response.ok
}

export async function previewAudience(brief: string): Promise<Segment[]> {
  const response = await fetch('/api/audience-previews', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ brief }),
  })
  if (!response.ok) throw new Error(await errorMessage(response))
  const body: { segments: Segment[] } = await response.json()
  return body.segments
}

/** Uses the message from the API, or a general one when a proxy answered. */
async function errorMessage(response: Response): Promise<string> {
  try {
    const body = await response.json()
    if (typeof body.error === 'string') return body.error
  } catch {
    // Not JSON.
  }
  return 'The server did not answer as expected. Try again in a moment.'
}
