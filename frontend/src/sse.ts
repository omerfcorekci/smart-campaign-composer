export type ServerEvent = { event: string; data: string }

/**
 * Reads Server-Sent Events from a response body. It covers what our API sends:
 * one "event" line and one "data" line per event, ended by an empty line.
 */
export async function* readEvents(body: ReadableStream<Uint8Array>): AsyncGenerator<ServerEvent> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) return
      buffer += decoder.decode(value, { stream: true })

      const blocks = buffer.split('\n\n')
      buffer = blocks.pop()! // The last block may not be complete yet.
      for (const block of blocks) yield parseEvent(block)
    }
  } finally {
    await reader.cancel().catch(() => {})
  }
}

function parseEvent(block: string): ServerEvent {
  const parsed: ServerEvent = { event: 'message', data: '' }
  for (const line of block.split('\n')) {
    if (line.startsWith('event: ')) parsed.event = line.slice('event: '.length)
    if (line.startsWith('data: ')) parsed.data = line.slice('data: '.length)
  }
  return parsed
}
