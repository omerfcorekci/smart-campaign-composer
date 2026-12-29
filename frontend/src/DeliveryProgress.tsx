import { useMutation } from '@tanstack/react-query'
import { cancelCampaign, type ChannelCounts } from './api'
import { Button } from './components/ui/button'
import { formatTime, useServerInfo } from './time'
import { useDelivery } from './useDelivery'

const number = new Intl.NumberFormat('en')

/** Green and red never touch, and every state also has a sign and a name. */
const states: { name: keyof ChannelCounts; label: string; sign: string; color: string }[] = [
  { name: 'sent', label: 'Sent', sign: '✓', color: 'bg-status-sent' },
  { name: 'skipped', label: 'Skipped', sign: '–', color: 'bg-status-skipped' },
  { name: 'canceled', label: 'Canceled', sign: '■', color: 'bg-status-canceled' },
  { name: 'failed', label: 'Failed', sign: '✕', color: 'bg-status-failed' },
  { name: 'checking', label: 'Checking', sign: '?', color: 'bg-status-checking' },
  { name: 'pending', label: 'Waiting', sign: '…', color: 'bg-status-pending' },
]

/** Shows how far the delivery of a campaign is, and keeps it up to date. */
export function DeliveryProgress({ campaignId, sendAt }: { campaignId: number; sendAt: string | null }) {
  const { status, connected } = useDelivery(campaignId)
  const cancel = useMutation({ mutationFn: () => cancelCampaign(campaignId) })
  const timeZone = useServerInfo()?.time_zone
  const scheduled = status?.scheduled ?? false
  const waiting = status !== undefined && status.sms.pending + status.email.pending > 0

  function confirmCancel() {
    const question = scheduled ? 'Cancel this campaign?' : 'Stop all messages that have not been sent yet?'
    if (window.confirm(question)) cancel.mutate()
  }

  return (
    <div className="space-y-5">
      {!connected && (
        <p role="status" className="text-destructive">
          Connection lost. Trying again…
        </p>
      )}
      {!status && connected && <p className="text-muted-foreground">Loading the delivery…</p>}
      {status && (
        <>
          {scheduled && waiting && sendAt && (
            <p className="font-medium">Scheduled for {formatTime(sendAt, timeZone)}</p>
          )}
          <Channel name="SMS" counts={status.sms} />
          <Channel name="Email" counts={status.email} />
          {status.b.messages > 0 && (
            <section aria-label="A/B test">
              <h3 className="font-medium">A/B test</h3>
              <ul className="mt-2 space-y-1 tabular-nums">
                {(['a', 'b'] as const).map((variant) => (
                  <li key={variant}>
                    Version {variant.toUpperCase()}: {number.format(status[variant].sent)} of{' '}
                    {number.format(status[variant].messages)} messages sent
                  </li>
                ))}
              </ul>
            </section>
          )}
          <p className="text-xs text-muted-foreground">
            Skipped: the person withdrew permission after the approval. Failed: the provider refused the message, or did not
            take it after several attempts. Canceled: stopped, and it did not arrive. Checking: it was on the way when the
            campaign was canceled, and the provider is being asked whether it got through.
          </p>
          {waiting && (
            <Button variant="destructive" onClick={confirmCancel} disabled={cancel.isPending}>
              {scheduled ? 'Cancel campaign' : 'Stop sending'}
            </Button>
          )}
          {cancel.isError && (
            <p role="alert" className="text-destructive">
              {cancel.error.message}
            </p>
          )}
        </>
      )}
    </div>
  )
}

function Channel({ name, counts }: { name: string; counts: ChannelCounts }) {
  const total = states.reduce((sum, state) => sum + counts[state.name], 0)
  // Few campaigns are canceled, so those states only show up when they are needed.
  const visible = states.filter(
    ({ name }) => (name !== 'canceled' && name !== 'checking') || counts[name] > 0,
  )
  const summary = visible.map((state) => `${counts[state.name]} ${state.label.toLowerCase()}`).join(', ')
  return (
    <section aria-label={`${name} delivery`}>
      <div className="flex items-baseline justify-between">
        <h3 className="font-medium">{name}</h3>
        <span className="text-muted-foreground tabular-nums">
          {number.format(total - counts.pending - counts.checking)} of {number.format(total)} finished
        </span>
      </div>
      <div role="img" aria-label={summary} className="mt-2 flex h-2 gap-0.5 overflow-hidden rounded-full">
        {states
          .filter((state) => counts[state.name] > 0)
          .map((state) => (
            <div
              key={state.name}
              title={`${state.label}: ${number.format(counts[state.name])}`}
              className={state.color}
              style={{ flexGrow: counts[state.name], flexBasis: 2 }}
            />
          ))}
      </div>
      <dl className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4">
        {visible.map((state) => (
          <div key={state.name} className="flex flex-col-reverse justify-end">
            <dt className="flex items-center gap-1.5 text-muted-foreground">
              <span aria-hidden className={`size-2 rounded-full ${state.color}`} />
              <span aria-hidden>{state.sign}</span>
              {state.label}
            </dt>
            <dd className="text-lg font-semibold tabular-nums">{number.format(counts[state.name])}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}
