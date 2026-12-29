import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import type { Content, Segment } from './api'
import { ContentEditor } from './ContentEditor'
import { FakeEventSource } from './fakeEventSource'

const segment: Segment = {
  name: 'main',
  rule: { any_of: [{ all_of: [{ type: 'all_users' }] }], unsupported: [] },
  reach: { matched: 20, sms: 12, email: 15 },
}
const text: Content = { sms: 'Merhaba {{first_name}}', email_subject: 'Konu', email_body: 'Metin' }
const campaign = {
  id: 7,
  longest_values: { first_name: 10 },
  character_limit: { sms: 160, email_subject: 80, email_body: 5000 },
}

const sse = (event: string, data: unknown) => `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`

/** Renders the editor. The body of the text stream is written by the test. */
function renderEditor(answers: { save?: () => Response; approve?: () => Response } = {}) {
  let stream!: ReadableStreamDefaultController<Uint8Array>
  let signal: AbortSignal | undefined
  const fetchMock = vi.fn(async (url: string, init: RequestInit) => {
    if (url === '/api/campaigns') return Response.json(campaign, { status: 201 })
    if (init.method === 'PUT') return answers.save!()
    if (url.endsWith('/approval')) return answers.approve!()
    signal = init.signal!
    return new Response(new ReadableStream({ start: (controller) => void (stream = controller) }))
  })
  vi.stubGlobal('fetch', fetchMock)
  const view = render(
    <QueryClientProvider client={new QueryClient()}>
      <ContentEditor brief="brief" segment={segment} />
    </QueryClientProvider>,
  )
  return {
    fetchMock,
    unmount: view.unmount,
    signal: () => signal,
    write: async (button = 'Write messages') => {
      const before = fetchMock.mock.calls.length
      fireEvent.click(screen.getByRole('button', { name: button }))
      await waitFor(() => expect(fetchMock.mock.calls.slice(before).some(([url]) => url.endsWith('/content'))).toBe(true))
    },
    push: (chunk: string) => stream.enqueue(new TextEncoder().encode(chunk)),
    close: () => stream.close(),
  }
}

const field = (label: string) => screen.getByLabelText<HTMLTextAreaElement>(label)

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

test('shows the text while it is written, then lets the marketer edit and save it', async () => {
  const save = vi.fn(() => Response.json({ ...text, sms: 'Selam' }))
  const editor = renderEditor({ save })
  await editor.write()

  editor.push(sse('draft', { ...text, sms: 'Mer', email_subject: '', email_body: '' }))
  await waitFor(() => expect(field('SMS').value).toBe('Mer'))
  expect(field('SMS').readOnly).toBe(true)

  editor.push(sse('done', text))
  expect(await screen.findByText('Saved')).toBeTruthy()
  expect(field('SMS').readOnly).toBe(false)
  expect(screen.getByText('up to 18 / 160 characters')).toBeTruthy()

  fireEvent.change(field('SMS'), { target: { value: 'Selam' } })
  expect(screen.getByText(/Save your changes/)).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
  expect(await screen.findByText('Saved')).toBeTruthy()
  const [url, init] = editor.fetchMock.mock.calls.at(-1)!
  expect(url).toBe('/api/campaigns/7/content')
  expect(JSON.parse(init.body as string)).toEqual({ ...text, sms: 'Selam' })
})

test('shows the problems of a rejected text and keeps it unsaved', async () => {
  const editor = renderEditor()
  await editor.write()
  const long = { ...text, sms: 'a'.repeat(161) }
  editor.push(sse('rejected', { content: long, problems: [{ field: 'sms', message: 'Too long.' }] }))

  expect(await screen.findByText('Too long.')).toBeTruthy()
  expect(field('SMS').getAttribute('aria-invalid')).toBe('true')
  expect(field('Email subject').getAttribute('aria-invalid')).toBe('false')
  expect(screen.getByText(/Save your changes/)).toBeTruthy()
})

test('shows why the backend refused an edit', async () => {
  const problems = [{ field: 'email_subject', message: 'This text is empty.' }]
  const editor = renderEditor({
    save: () => Response.json({ error: 'The text cannot be saved yet.', problems }, { status: 422 }),
  })
  await editor.write()
  editor.push(sse('done', text))
  await screen.findByText('Saved')

  fireEvent.change(field('Email subject'), { target: { value: '' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
  expect(await screen.findByText('This text is empty.')).toBeTruthy()
  expect(screen.getByRole('alert').textContent).toBe('The text cannot be saved yet.')
  expect(field('Email subject').value).toBe('')
})

test('removes half a text when the connection is lost', async () => {
  const editor = renderEditor()
  await editor.write()
  editor.push(sse('draft', { ...text, email_body: 'Met' }))
  await waitFor(() => expect(field('Email body').value).toBe('Met'))
  editor.close()

  expect((await screen.findByRole('alert')).textContent).toContain('connection was lost')
  expect(screen.queryByLabelText('SMS')).toBeNull()
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Write messages' }).disabled).toBe(false)
})

test('asks before it replaces an edit, and reuses the campaign', async () => {
  const editor = renderEditor()
  await editor.write()
  editor.push(sse('done', text))
  await screen.findByText('Saved')
  fireEvent.change(field('SMS'), { target: { value: 'Selam' } })

  const confirm = vi.fn(() => false)
  vi.stubGlobal('confirm', confirm)
  fireEvent.click(screen.getByRole('button', { name: 'Write again' }))
  expect(confirm).toHaveBeenCalledOnce()
  expect(field('SMS').value).toBe('Selam')

  confirm.mockReturnValue(true)
  await editor.write('Write again')
  editor.push(sse('done', text))
  await screen.findByText('Saved')
  expect(editor.fetchMock.mock.calls.filter(([url]) => url === '/api/campaigns')).toHaveLength(1)
})

test('stops the model when the editor is closed', async () => {
  const editor = renderEditor()
  await editor.write()
  await waitFor(() => expect(editor.signal()).toBeDefined())
  editor.unmount()
  expect(editor.signal()!.aborted).toBe(true)
})

test('approves exactly the saved text, locks it, and follows the delivery', async () => {
  FakeEventSource.install()
  const editor = renderEditor({ approve: () => Response.json({ sms: 12, email: 15, send_at: null }) })
  await editor.write()
  editor.push(sse('done', text))
  await screen.findByText('Saved')
  expect(screen.getByRole('region', { name: 'Preview' }).textContent).toContain('Merhaba Zeynep')

  const confirm = vi.fn(() => false)
  vi.stubGlobal('confirm', confirm)
  fireEvent.click(screen.getByRole('button', { name: 'Approve and send' }))
  expect(confirm).toHaveBeenCalledWith('Send about 12 SMS and 15 emails now? Sent messages cannot be taken back.')
  expect(editor.fetchMock.mock.calls.some(([url]) => url.endsWith('/approval'))).toBe(false)

  confirm.mockReturnValue(true)
  fireEvent.click(screen.getByRole('button', { name: 'Approve and send' }))
  expect(await screen.findByText('Approved. 12 SMS and 15 emails are queued.')).toBeTruthy()
  const [, init] = editor.fetchMock.mock.calls.find(([url]) => url === '/api/campaigns/7/approval')!
  expect(JSON.parse(init.body as string)).toEqual({ content: text, send_at: null })
  expect(field('SMS').readOnly).toBe(true)
  expect(screen.queryByRole('button')).toBeNull()
  expect(FakeEventSource.last.url).toBe('/api/campaigns/7/events')
})

test('cannot approve an unsaved edit', async () => {
  const editor = renderEditor()
  await editor.write()
  editor.push(sse('done', text))
  await screen.findByText('Saved')
  fireEvent.change(field('SMS'), { target: { value: 'Selam' } })
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Approve and send' }).disabled).toBe(true)
})

test('stays editable when the approval is refused', async () => {
  const editor = renderEditor({ approve: () => Response.json({ error: 'Nothing was sent.' }, { status: 409 }) })
  await editor.write()
  editor.push(sse('done', text))
  await screen.findByText('Saved')
  vi.stubGlobal('confirm', () => true)
  fireEvent.click(screen.getByRole('button', { name: 'Approve and send' }))
  expect((await screen.findByRole('alert')).textContent).toBe('Nothing was sent.')
  expect(field('SMS').readOnly).toBe(false)
})

test('approves for a later time', async () => {
  FakeEventSource.install()
  const sendAt = '2027-01-02T09:00'
  const editor = renderEditor({
    approve: () => Response.json({ sms: 12, email: 15, send_at: new Date(sendAt).toISOString() }),
  })
  await editor.write()
  editor.push(sse('done', text))
  await screen.findByText('Saved')

  fireEvent.click(screen.getByRole('checkbox', { name: 'Send later' }))
  const approve = screen.getByRole<HTMLButtonElement>('button', { name: 'Approve and schedule' })
  expect(approve.disabled).toBe(true) // no time yet
  fireEvent.change(screen.getByLabelText('Send time'), { target: { value: sendAt } })
  const confirm = vi.fn(() => true)
  vi.stubGlobal('confirm', confirm)
  fireEvent.click(approve)

  expect(await screen.findByText(/will be sent on Jan 2, 2027/)).toBeTruthy()
  expect(confirm.mock.calls[0]).toEqual([expect.stringContaining('emails on Jan 2, 2027')])
  const [, init] = editor.fetchMock.mock.calls.find(([url]) => url.endsWith('/approval'))!
  expect(JSON.parse(init.body as string).send_at).toBe(new Date(sendAt).toISOString())
})
