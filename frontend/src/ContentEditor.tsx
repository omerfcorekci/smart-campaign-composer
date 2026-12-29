import { useMutation } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import {
  ApiError,
  approveCampaign,
  type Campaign,
  type Content,
  createCampaign,
  type Problem,
  saveContent,
  type Segment,
  type Version,
  writeContent,
} from './api'
import { Button } from './components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { Input } from './components/ui/input'
import { DeliveryProgress } from './DeliveryProgress'
import { MessagePreview } from './MessagePreview'
import { TextFields } from './TextFields'
import { formatTime, toInputValue } from './time'

const EMPTY: Content = { sms: '', email_subject: '', email_body: '' }

/** One text on the screen, and what the backend knows about it. */
type Draft = {
  text: Content
  saved?: Content
  edited: boolean
  problems: Problem[]
  /** The original at the time this text was written from it. */
  original?: Content
}

const languageNames = new Intl.DisplayNames('en', { type: 'language' })
const number = new Intl.NumberFormat('en')

const keyOf = (version: Version) => version.language
const versionsOf = (campaign: Campaign): Version[] => campaign.languages.map(({ code }) => ({ language: code }))
const sameText = (a?: Content, b?: Content) =>
  a !== undefined && b !== undefined && a.sms === b.sms && a.email_subject === b.email_subject && a.email_body === b.email_body

export function ContentEditor({ brief, segment }: { brief: string; segment: Segment }) {
  const [campaign, setCampaign] = useState<Campaign>()
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [active, setActive] = useState<Version>()
  const [writing, setWriting] = useState(false)
  const [error, setError] = useState<string>()
  const [later, setLater] = useState(false)
  const [sendAt, setSendAt] = useState('') // value of the datetime-local input

  // Leaving the editor also stops the model.
  const running = useRef<AbortController>(undefined)
  useEffect(() => () => running.current?.abort(), [])

  const versions = campaign ? versionsOf(campaign) : []
  const draft = active && drafts[keyOf(active)]
  const original = versions[0] && drafts[keyOf(versions[0])]

  function update(version: Version, change: Partial<Draft>) {
    const empty: Draft = { text: EMPTY, edited: false, problems: [] }
    setDrafts((all) => ({ ...all, [keyOf(version)]: { ...(all[keyOf(version)] ?? empty), ...change } }))
  }

  function messageOf(cause: unknown): string {
    return cause instanceof ApiError ? cause.message : 'The server cannot be reached. Try again in a moment.'
  }

  /** Writes one text. The result is the stored text, or nothing if it was rejected. */
  async function writeOne(target: Campaign, version: Version, signal: AbortSignal, from?: Content) {
    let stored: Content | undefined
    for await (const event of writeContent(target.id, version, signal)) {
      update(version, { text: event.content })
      if (event.type === 'done') {
        stored = event.content
        update(version, { saved: event.content, original: from })
      }
      if (event.type === 'rejected') update(version, { problems: event.problems, original: from })
    }
    return stored
  }

  /** Writes the given text again, or all of them the first time. */
  async function write(again?: Version) {
    if (draft?.edited && !window.confirm('Your edits will be replaced. Write this text again?')) return
    const controller = new AbortController()
    running.current = controller
    setWriting(true)
    setError(undefined)
    let current: Version | undefined
    let before: Content | undefined
    try {
      const target = campaign ?? (await createCampaign(brief, segment.rule))
      if (controller.signal.aborted) return
      setCampaign(target)
      const all = versionsOf(target)
      let first = original?.saved
      for (const version of again ? [again] : all) {
        current = version
        before = drafts[keyOf(version)]?.saved
        setActive(version)
        update(version, { text: EMPTY, edited: false, problems: [] })
        const isOriginal = keyOf(version) === keyOf(all[0])
        const stored = await writeOne(target, version, controller.signal, isOriginal ? undefined : first)
        if (isOriginal) first = stored
        // The other languages follow the original, so it has to be right first.
        if (!stored) break
        // Reading starts with the original.
        if (!again && version === all.at(-1)) setActive(all[0])
      }
    } catch (cause) {
      if (controller.signal.aborted) return
      setError(messageOf(cause))
      // Never leave half a text that looks finished.
      if (current) update(current, { text: before ?? EMPTY })
    }
    setWriting(false)
  }

  const save = useMutation({
    mutationFn: ({ version, text }: { version: Version; text: Content }) => saveContent(campaign!.id, version, text),
    onMutate: ({ version }) => {
      setError(undefined)
      update(version, { problems: [] })
    },
    onSuccess: (saved, { version }) => update(version, { saved }),
    onError: (cause, { version }) => {
      setError(messageOf(cause))
      if (cause instanceof ApiError) update(version, { problems: cause.problems })
    },
  })

  const approve = useMutation({
    mutationFn: (time: Date | null) =>
      approveCampaign(
        campaign!.id,
        versions.map((version) => ({ ...version, ...drafts[keyOf(version)].text })),
        time,
      ),
    onMutate: () => setError(undefined),
    onError: (cause) => setError(messageOf(cause)),
  })

  function confirmApproval() {
    const { sms, email } = segment.reach
    const time = later ? new Date(sendAt) : null
    const question = time
      ? `Send about ${sms} SMS and ${email} emails on ${formatTime(time)}?`
      : `Send about ${sms} SMS and ${email} emails now? Sent messages cannot be taken back.`
    if (window.confirm(question)) approve.mutate(time)
  }

  const started = writing || (draft !== undefined && !sameText(draft.text, EMPTY))
  const busy = writing || save.isPending || approve.isPending
  const editable = started && !writing && !approve.isSuccess
  const isSaved = (version: Version) => {
    const { saved, text } = drafts[keyOf(version)] ?? {}
    return sameText(saved, text)
  }
  const unsaved = versions.filter((version) => !isSaved(version))
  const outdated = draft?.original !== undefined && original?.saved !== undefined && !sameText(draft.original, original.saved)

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>Messages</h2>
        </CardTitle>
        <CardAction>
          {!approve.isSuccess && (
            <Button
              variant={started ? 'outline' : 'default'}
              onClick={() => write(started ? active : undefined)}
              disabled={busy}
            >
              {writing ? 'Writing…' : started ? 'Write again' : 'Write messages'}
            </Button>
          )}
        </CardAction>
      </CardHeader>
      <CardContent className="space-y-5">
        {!started && !error && (
          <p className="text-muted-foreground">
            Write the SMS and the email for this audience, in the language of each person, then edit them here.
          </p>
        )}

        {started && campaign && versions.length > 1 && (
          <div role="group" aria-label="Language" className="flex flex-wrap gap-2">
            {campaign.languages.map(({ code, people }) => (
              <Button
                key={code}
                variant={active?.language === code ? 'secondary' : 'ghost'}
                aria-pressed={active?.language === code}
                onClick={() => setActive({ language: code })}
                disabled={writing}
              >
                {languageNames.of(code)}
                <span className="text-muted-foreground">{number.format(people)}</span>
              </Button>
            ))}
          </div>
        )}

        {started && campaign && active && draft && (
          <TextFields
            campaign={campaign}
            language={active.language}
            text={draft.text}
            problems={draft.problems}
            readOnly={!editable || busy}
            onChange={(text) => update(active, { text, edited: true })}
          />
        )}

        {editable && outdated && (
          <p className="text-destructive">
            The {languageNames.of(versions[0].language)} text changed after this one was written. Write this one again, or
            check that it still says the same.
          </p>
        )}

        {error && (
          <p role="alert" className="text-destructive">
            {error}
          </p>
        )}

        {started && !writing && active && draft && <MessagePreview content={draft.text} language={active.language} />}

        {editable && (
          <div className="flex flex-wrap items-center gap-3">
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                className="accent-primary"
                checked={later}
                onChange={(event) => setLater(event.target.checked)}
              />
              Send later
            </label>
            {later && (
              <Input
                type="datetime-local"
                aria-label="Send time"
                className="w-auto"
                min={toInputValue(new Date())}
                value={sendAt}
                onChange={(event) => setSendAt(event.target.value)}
              />
            )}
          </div>
        )}

        {editable && active && draft && (
          <div className="flex flex-wrap items-center gap-3">
            <Button
              variant="outline"
              onClick={() => save.mutate({ version: active, text: draft.text })}
              disabled={isSaved(active) || busy}
            >
              {save.isPending ? 'Saving…' : 'Save changes'}
            </Button>
            <Button onClick={confirmApproval} disabled={unsaved.length > 0 || busy || (later && sendAt === '')}>
              {approve.isPending ? 'Approving…' : later ? 'Approve and schedule' : 'Approve and send'}
            </Button>
            <span role="status" className="text-muted-foreground">
              {unsaved.length === 0
                ? 'Saved'
                : `Not saved yet: ${unsaved.map(({ language }) => languageNames.of(language)).join(', ')}`}
            </span>
          </div>
        )}

        {approve.data && (
          <p role="status" className="font-medium">
            Approved. {approve.data.sms} SMS and {approve.data.email} emails{' '}
            {approve.data.send_at ? `will be sent on ${formatTime(approve.data.send_at)}` : 'are queued'}.
          </p>
        )}
        {approve.data && campaign && <DeliveryProgress campaignId={campaign.id} sendAt={approve.data.send_at} />}
      </CardContent>
    </Card>
  )
}
