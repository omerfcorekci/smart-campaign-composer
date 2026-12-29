import { expect, test } from 'vitest'
import { readEvents, type ServerEvent } from './sse'

test('reads events no matter how the bytes are split', async () => {
  const bytes = new TextEncoder().encode('event: draft\ndata: {"sms":"ağ"}\n\nevent: done\ndata: {}\n\nevent: cut')
  for (const size of [1, 2, 7, bytes.length]) {
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        for (let i = 0; i < bytes.length; i += size) controller.enqueue(bytes.slice(i, i + size))
        controller.close()
      },
    })
    const events: ServerEvent[] = []
    for await (const event of readEvents(body)) events.push(event)
    // The unfinished event at the end is dropped.
    expect(events).toEqual([
      { event: 'draft', data: '{"sms":"ağ"}' },
      { event: 'done', data: '{}' },
    ])
  }
})
