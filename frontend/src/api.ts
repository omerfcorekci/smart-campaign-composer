import { readEvents } from './sse'

type Period = { period: 'all_time' } | { period: 'last_days'; days: number }
type Threshold = 'at_least' | 'at_most'

export type Condition =
  | { type: 'all_users' }
  | { type: 'city'; operator: 'in' | 'not_in'; cities: string[] }
  | ({ type: 'event_count'; event: 'cart_add' | 'purchase'; operator: Threshold; count: number } & Period)
  | ({ type: 'purchase_total'; operator: Threshold; amount: number } & Period)
  | ({ type: 'abandoned_cart' } & Period)

/** Selects the users who match every condition of at least one group. */
export type Rule = { any_of: { all_of: Condition[] }[]; unsupported: string[] }

export type Segment = {
  name: 'main' | 'earlier_buyers'
  rule: Rule
  reach: { matched: number; sms: number; email: number }
}

/** Text of a campaign. It may contain variables such as {{first_name}}. */
export type Content = { sms: string; email_subject: string; email_body: string }
export type ContentField = keyof Content

export type Problem = { field: string; message: string }

/** Says which text of a campaign is meant. */
export type Version = { language: string; variant: 'A' | 'B' }

export type Campaign = {
  id: number
  /** Languages of the recipients, the most common first. Each needs a text. */
  languages: { code: string; people: number }[]
  /** Length of the longest value of each variable. */
  longest_values: Record<string, number>
  character_limit: Record<ContentField, number>
}

export type WriteEvent =
  | { type: 'draft' | 'done'; content: Content }
  | { type: 'rejected'; content: Content; problems: Problem[] }

/** An error with a message for the marketer. */
export class ApiError extends Error {
  constructor(
    message: string,
    readonly problems: Problem[] = [],
  ) {
    super(message)
  }
}

/** The name of the model, or "mock". */
export async function fetchLanguageModel(): Promise<string> {
  const response = await send('GET', '/api/info')
  const body: { language_model: string } = await response.json()
  return body.language_model
}

export async function fetchReadiness(): Promise<boolean> {
  const response = await fetch('/api/readyz')
  return response.ok
}

export async function previewAudience(brief: string): Promise<Segment[]> {
  const response = await send('POST', '/api/audience-previews', { brief })
  const body: { segments: Segment[] } = await response.json()
  return body.segments
}

export async function createCampaign(brief: string, rule: Rule): Promise<Campaign> {
  const response = await send('POST', '/api/campaigns', { brief, rule })
  return response.json()
}

const textUrl = (id: number, { language, variant }: Version) => `/api/campaigns/${id}/texts/${language}/${variant}`

export async function saveContent(id: number, version: Version, content: Content): Promise<Content> {
  const response = await send('PUT', textUrl(id, version), content)
  return response.json()
}

/** send_at is null when the campaign goes out right after the approval. */
export type Approval = { sms: number; email: number; send_at: string | null }

/** Approves exactly these texts. The backend refuses if it has stored others. */
export async function approveCampaign(id: number, texts: (Version & Content)[], sendAt: Date | null): Promise<Approval> {
  const response = await send('POST', `/api/campaigns/${id}/approval`, { texts, send_at: sendAt })
  return response.json()
}

/** Stops every message that has not been sent yet. */
export async function cancelCampaign(id: number): Promise<void> {
  await send('POST', `/api/campaigns/${id}/cancellation`)
}

export type ChannelCounts = { pending: number; sent: number; failed: number; skipped: number; canceled: number }
export type VariantCounts = { messages: number; sent: number }
/** b has no messages when the campaign is not an A/B test. */
export type DeliveryStatus = { sms: ChannelCounts; email: ChannelCounts; a: VariantCounts; b: VariantCounts }

export const isFinished = (status: DeliveryStatus) => status.sms.pending === 0 && status.email.pending === 0

export type ApprovedCampaign = {
  id: number
  brief: string
  approved_at: string
  send_at: string | null
  status: DeliveryStatus
}

export async function listCampaigns(): Promise<ApprovedCampaign[]> {
  const response = await send('GET', '/api/campaigns')
  const body: { campaigns: ApprovedCampaign[] } = await response.json()
  return body.campaigns
}

/**
 * Lets the model write the text and yields it while it grows. The last event is
 * "done" or "rejected"; anything else ends in an ApiError.
 *
 * This is a POST read with fetch. EventSource only supports GET, and it would
 * reconnect by itself and start the model again.
 */
export async function* writeContent(id: number, version: Version, signal: AbortSignal): AsyncGenerator<WriteEvent> {
  const response = await send('POST', textUrl(id, version), undefined, signal)
  for await (const { event, data } of readEvents(response.body!)) {
    const body = JSON.parse(data)
    switch (event) {
      case 'draft':
        yield { type: 'draft', content: body }
        break
      case 'done':
        yield { type: 'done', content: body }
        return
      case 'rejected':
        yield { type: 'rejected', content: body.content, problems: body.problems }
        return
      case 'error':
        throw new ApiError(body.error)
    }
  }
  throw new ApiError('The connection was lost before the text was finished. Try again.')
}

async function send(method: string, url: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
  const response = await fetch(url, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal,
  })
  if (!response.ok) throw await readError(response)
  return response
}

/** Uses the message from the API, or a general one when a proxy answered. */
async function readError(response: Response): Promise<ApiError> {
  try {
    const body = await response.json()
    if (typeof body.error === 'string') return new ApiError(body.error, body.problems)
  } catch {
    // Not JSON.
  }
  return new ApiError('The server did not answer as expected. Try again in a moment.')
}
