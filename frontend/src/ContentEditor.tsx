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
import { cityOf, formatTime, formatWallClock, useServerInfo } from './time'

const EMPTY: Content = { sms: '', email_subject: '', email_body: '' }

/** One text on the screen, and what the backend knows about it. */
type Draft = {
  text: Content
  saved?: Content
  edited: boolean
  problems: Problem[]
  /** The text that this one was written from, as it was at that time. */
  source?: Content
}

const languageNames = new Intl.DisplayNames('en', { type: 'language' })
const number = new Intl.NumberFormat('en')

const keyOf = ({ language, variant }: Version) => `${language} ${variant}`

/** All texts of a campaign, each one after the text that it is written from. */
function versionsOf(campaign: Campaign, abTest: boolean): Version[] {
  const variants = abTest ? (['A', 'B'] as const) : (['A'] as const)
  return campaign.languages.flatMap(({ code }) => variants.map((variant) => ({ language: code, variant })))
}

/** The backend writes B from A, and other languages from the first one. */
function sourceOf(version: Version, mainLanguage: string): Version | undefined {
  if (version.language !== mainLanguage) return { ...version, language: mainLanguage }
  return version.variant === 'B' ? { ...version, variant: 'A' } : undefined
}

const sameText = (a?: Content, b?: Content) =>
  a !== undefined && b !== undefined && a.sms === b.sms && a.email_subject === b.email_subject && a.email_body === b.email_body

export function ContentEditor({ brief, segment }: { brief: string; segment: Segment }) {
  const [campaign, setCampaign] = useState<Campaign>()
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [active, setActive] = useState<Version>()
  const [abTest, setAbTest] = useState(false)
  const [writing, setWriting] = useState(false)
  const [error, setError] = useState<string>()
  const [later, setLater] = useState(false)
  const [sendAt, setSendAt] = useState('') // on the server's wall clock
  const info = useServerInfo()

  // Leaving the editor also stops the model.
  const running = useRef<AbortController>(undefined)
  useEffect(() => () => running.current?.abort(), [])

  const versions = campaign ? versionsOf(campaign, abTest) : []
  const draft = active && drafts[keyOf(active)]
  const source = active && versions[0] && sourceOf(active, versions[0].language)
  const sourceNow = source && drafts[keyOf(source)]?.saved

  function update(version: Version, change: Partial<Draft>) {
    const empty: Draft = { text: EMPTY, edited: false, problems: [] }
    setDrafts((all) => ({ ...all, [keyOf(version)]: { ...(all[keyOf(version)] ?? empty), ...change } }))
  }

  function messageOf(cause: unknown): string {
    return cause instanceof ApiError ? cause.message : 'The server cannot be reached. Try again in a moment.'
  }

  /** Writes one text. The result is the stored text, or nothing if it was rejected. */
  async function writeOne(target: Campaign, version: Version, signal: AbortSignal, source?: Content) {
    let stored: Content | undefined
    for await (const event of writeContent(target.id, version, signal)) {
      update(version, { text: event.content })
      if (event.type === 'done') {
        stored = event.content
        update(version, { saved: event.content, source })
      }
      if (event.type === 'rejected') update(version, { problems: event.problems, source })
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
      const all = versionsOf(target, abTest)
      const saved = new Map(all.map((version) => [keyOf(version), drafts[keyOf(version)]?.saved]))
      for (const version of again ? [again] : all) {
        current = version
        before = saved.get(keyOf(version))
        setActive(version)
        update(version, { text: EMPTY, edited: false, problems: [] })
        const from = sourceOf(version, all[0].language)
        const stored = await writeOne(target, version, controller.signal, from && saved.get(keyOf(from)))
        // The next texts follow this one, so it has to be right first.
        if (!stored) break
        saved.set(keyOf(version), stored)
        // Reading starts with the first text.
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
    mutationFn: () =>
      approveCampaign(
        campaign!.id,
        versions.map((version) => ({ ...version, ...drafts[keyOf(version)].text })),
        later ? sendAt : '',
      ),
    onMutate: () => setError(undefined),
    onError: (cause) => setError(messageOf(cause)),
  })

  function confirmApproval() {
    const { sms, email } = segment.reach
    const question = later
      ? `Send about ${sms} SMS and ${email} emails on ${formatWallClock(sendAt)}?`
      : `Send about ${sms} SMS and ${email} emails now? Sent messages cannot be taken back.`
    if (window.confirm(question)) approve.mutate()
  }

  const started = writing || (draft !== undefined && !sameText(draft.text, EMPTY))
  const busy = writing || save.isPending || approve.isPending
  const editable = started && !writing && !approve.isSuccess
  const isSaved = (version: Version) => {
    const { saved, text } = drafts[keyOf(version)] ?? {}
    return sameText(saved, text)
  }
  const unsaved = versions.filter((version) => !isSaved(version))
  const outdated = draft?.source !== undefined && sourceNow !== undefined && !sameText(draft.source, sourceNow)
  const readersOf = ({ language }: Version) => {
    const people = campaign?.languages.find(({ code }) => code === language)?.people ?? 0
    return `${abTest ? 'half of ' : ''}${number.format(people)} people`
  }
  const nameOf = ({ language, variant }: Version) =>
    abTest ? `${languageNames.of(language)} ${variant}` : `${languageNames.of(language)}`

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

        {/* The choice is part of the campaign once the first text exists. */}
        {!started && !campaign && (
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              className="accent-primary"
              checked={abTest}
              onChange={(event) => setAbTest(event.target.checked)}
            />
            Test two versions (A/B): each half of the audience gets one of them
          </label>
        )}

        {started && campaign && active && versions.length > 1 && (
          <div className="flex flex-wrap gap-x-6 gap-y-2">
            {campaign.languages.length > 1 && (
              <div role="group" aria-label="Language" className="flex gap-2">
                {campaign.languages.map(({ code, people }) => (
                  <Button
                    key={code}
                    variant={active.language === code ? 'secondary' : 'ghost'}
                    aria-pressed={active.language === code}
                    onClick={() => setActive({ ...active, language: code })}
                    disabled={writing}
                  >
                    {languageNames.of(code)}
                    <span className="text-muted-foreground">{number.format(people)}</span>
                  </Button>
                ))}
              </div>
            )}
            {abTest && (
              <div role="group" aria-label="Version" className="flex gap-2">
                {(['A', 'B'] as const).map((variant) => (
                  <Button
                    key={variant}
                    variant={active.variant === variant ? 'secondary' : 'ghost'}
                    aria-pressed={active.variant === variant}
                    onClick={() => setActive({ ...active, variant })}
                    disabled={writing}
                  >
                    Version {variant}
                  </Button>
                ))}
              </div>
            )}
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

        {editable && outdated && source && (
          <p className="text-destructive">
            The {nameOf(source)} text changed after this one was written. Write this one again, or check that it still fits.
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
              <>
                <Input
                  type="datetime-local"
                  aria-label="Send time"
                  className="w-auto"
                  min={info?.local_time}
                  value={sendAt}
                  onChange={(event) => setSendAt(event.target.value)}
                />
                {info && (
                  <span className="text-muted-foreground">
                    {cityOf(info.time_zone)} time, where it is now {formatWallClock(info.local_time)}
                  </span>
                )}
              </>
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
                : `You cannot approve yet. Not saved: ${unsaved.map((version) => `${nameOf(version)} (${readersOf(version)})`).join(', ')}`}
            </span>
          </div>
        )}

        {approve.data && (
          <p role="status" className="font-medium">
            Approved. {approve.data.sms} SMS and {approve.data.email} emails{' '}
            {approve.data.send_at ? `will be sent on ${formatTime(approve.data.send_at, info?.time_zone)}` : 'are queued'}.
          </p>
        )}
        {approve.data && campaign && <DeliveryProgress campaignId={campaign.id} sendAt={approve.data.send_at} />}
      </CardContent>
    </Card>
  )
}
