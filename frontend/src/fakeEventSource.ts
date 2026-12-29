import { vi } from 'vitest'

/** Stands in for the browser's EventSource, which jsdom does not have. */
export class FakeEventSource {
  static CLOSED = 2
  static all: FakeEventSource[] = []
  static get last() {
    return FakeEventSource.all.at(-1)!
  }
  static install() {
    FakeEventSource.all = []
    vi.stubGlobal('EventSource', FakeEventSource)
  }

  readyState = 1
  onerror: () => void = () => {}
  private listener: (event: { data: string }) => void = () => {}

  constructor(readonly url: string) {
    FakeEventSource.all.push(this)
  }
  addEventListener(_: string, listener: (event: { data: string }) => void) {
    this.listener = listener
  }
  close() {
    this.readyState = FakeEventSource.CLOSED
  }
  send(data: unknown) {
    this.listener({ data: JSON.stringify(data) })
  }
  fail(readyState: number) {
    this.readyState = readyState
    this.onerror()
  }
}
