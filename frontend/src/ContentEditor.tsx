import { useMutation } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import {
  ApiError,
  approveCampaign,
  type Campaign,
  type Content,
  type ContentField,
  createCampaign,
  type Problem,
  type Segment,
  saveContent,
  writeContent,
} from './api'
import { Button } from './components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { Input } from './components/ui/input'
import { Label } from './components/ui/label'
import { Textarea } from './components/ui/textarea'
import { DeliveryProgress } from './DeliveryProgress'
import { longestLength } from './longestLength'
import { MessagePreview } from './MessagePreview'
import { formatTime, toInputValue } from './time'

const EMPTY: Content = { sms: '', email_subject: '', email_body: '' }

const fields: { name: ContentField; label: string }[] = [
  { name: 'sms', label: 'SMS' },
  { name: 'email_subject', label: 'Email subject' },
  { name: 'email_body', label: 'Email body' },
]

export function ContentEditor({ brief, segment }: { brief: string; segment: Segment }) {
  const [campaign, setCampaign] = useState<Campaign>()
  const [text, setText] = useState(EMPTY)
  const [saved, setSaved] = useState<Content>() // what the backend has stored
  const [edited, setEdited] = useState(false)
  const [writing, setWriting] = useState(false)
  const [problems, setProblems] = useState<Problem[]>([])
  const [error, setError] = useState<string>()
  const [later, setLater] = useState(false)
  const [sendAt, setSendAt] = useState('') // value of the datetime-local input

  // Leaving the editor also stops the model.
  const running = useRef<AbortController>(undefined)
  useEffect(() => () => running.current?.abort(), [])

  function showError(cause: unknown) {
    setError(cause instanceof ApiError ? cause.message : 'The server cannot be reached. Try again in a moment.')
    setProblems(cause instanceof ApiError ? cause.problems : [])
  }

  async function write() {
    if (edited && !window.confirm('Your edits will be replaced. Write the messages again?')) return
    const controller = new AbortController()
    running.current = controller
    setWriting(true)
    setError(undefined)
    setProblems([])
    setText(EMPTY)
    try {
      const target = campaign ?? (await createCampaign(brief, segment.rule))
      if (controller.signal.aborted) return
      setCampaign(target)
      for await (const event of writeContent(target.id, controller.signal)) {
        setText(event.content)
        if (event.type === 'done') setSaved(event.content)
        if (event.type === 'rejected') setProblems(event.problems)
      }
      setEdited(false)
    } catch (cause) {
      if (controller.signal.aborted) return
      showError(cause)
      setText(saved ?? EMPTY) // Never leave half a text that looks finished.
      setEdited(false)
    }
    setWriting(false)
  }

  const save = useMutation({
    mutationFn: (content: Content) => saveContent(campaign!.id, content),
    onMutate: () => {
      setError(undefined)
      setProblems([])
    },
    onSuccess: setSaved,
    onError: showError,
  })

  const approve = useMutation({
    mutationFn: (time: Date | null) => approveCampaign(campaign!.id, text, time),
    onMutate: () => {
      setError(undefined)
      setProblems([])
    },
    onError: showError,
  })

  function confirmApproval() {
    const { sms, email } = segment.reach
    const time = later ? new Date(sendAt) : null
    const question = time
      ? `Send about ${sms} SMS and ${email} emails on ${formatTime(time)}?`
      : `Send about ${sms} SMS and ${email} emails now? Sent messages cannot be taken back.`
    if (window.confirm(question)) approve.mutate(time)
  }

  function change(field: ContentField, value: string) {
    setText({ ...text, [field]: value })
    setEdited(true)
  }

  const started = writing || text !== EMPTY
  const busy = writing || save.isPending || approve.isPending
  const isSaved = saved !== undefined && fields.every(({ name }) => saved[name] === text[name])

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>Messages</h2>
        </CardTitle>
        <CardAction>
          {!approve.isSuccess && (
            <Button variant={started ? 'outline' : 'default'} onClick={write} disabled={busy}>
              {writing ? 'Writing…' : started ? 'Write again' : 'Write messages'}
            </Button>
          )}
        </CardAction>
      </CardHeader>
      <CardContent className="space-y-5">
        {!started && !error && (
          <p className="text-muted-foreground">Write the SMS and the email for this audience, then edit them here.</p>
        )}

        {started &&
          fields.map(({ name, label }) => (
            <TextField
              key={name}
              name={name}
              label={label}
              value={text[name]}
              campaign={campaign}
              disabled={busy || approve.isSuccess}
              problems={problems.filter((problem) => problem.field === name)}
              onChange={(value) => change(name, value)}
            />
          ))}

        {error && (
          <p role="alert" className="text-destructive">
            {error}
          </p>
        )}

        {started && !writing && <MessagePreview content={text} />}

        {started && !writing && !approve.isSuccess && (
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

        {started && !writing && !approve.isSuccess && (
          <div className="flex flex-wrap items-center gap-3">
            <Button variant="outline" onClick={() => save.mutate(text)} disabled={isSaved || busy}>
              {save.isPending ? 'Saving…' : 'Save changes'}
            </Button>
            <Button onClick={confirmApproval} disabled={!isSaved || busy || (later && sendAt === '')}>
              {approve.isPending ? 'Approving…' : later ? 'Approve and schedule' : 'Approve and send'}
            </Button>
            <span role="status" className="text-muted-foreground">
              {isSaved ? 'Saved' : 'Save your changes before you approve.'}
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

type TextFieldProps = {
  name: ContentField
  label: string
  value: string
  campaign?: Campaign
  disabled: boolean
  problems: Problem[]
  onChange: (value: string) => void
}

function TextField({ name, label, value, campaign, disabled, problems, onChange }: TextFieldProps) {
  const length = campaign ? longestLength(value, campaign.longest_values) : 0
  const limit = campaign?.character_limit[name] ?? 0
  const tooLong = campaign !== undefined && length > limit
  const shared = {
    id: name,
    value,
    // Read-only instead of disabled, so the text stays readable while it grows.
    readOnly: disabled,
    'aria-invalid': tooLong || problems.length > 0,
    'aria-describedby': `${name}-notes`,
    lang: 'tr',
  }
  return (
    <div className="space-y-2">
      <Label htmlFor={name}>{label}</Label>
      {name === 'email_subject' ? (
        <Input {...shared} onChange={(event) => onChange(event.target.value)} />
      ) : (
        <Textarea {...shared} onChange={(event) => onChange(event.target.value)} />
      )}
      <div id={`${name}-notes`} className="flex justify-between gap-4 text-xs text-muted-foreground">
        <ul className="text-destructive">
          {problems.map((problem) => (
            <li key={problem.message}>{problem.message}</li>
          ))}
        </ul>
        {campaign && (
          <span className={tooLong ? 'whitespace-nowrap text-destructive' : 'whitespace-nowrap'}>
            {value.includes('{{') && 'up to '}
            {length} / {limit} characters
          </span>
        )}
      </div>
    </div>
  )
}
