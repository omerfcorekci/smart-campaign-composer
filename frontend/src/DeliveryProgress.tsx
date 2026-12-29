import type { ChannelCounts } from './api'
import { useDelivery } from './useDelivery'

const number = new Intl.NumberFormat('en')

/** Green and red never touch, and every state also has a sign and a name. */
const states: { name: keyof ChannelCounts; label: string; sign: string; color: string }[] = [
  { name: 'sent', label: 'Sent', sign: '✓', color: 'bg-status-sent' },
  { name: 'skipped', label: 'Skipped', sign: '–', color: 'bg-status-skipped' },
  { name: 'failed', label: 'Failed', sign: '✕', color: 'bg-status-failed' },
  { name: 'pending', label: 'Waiting', sign: '…', color: 'bg-status-pending' },
]

/** Shows how far the delivery of a campaign is, and keeps it up to date. */
export function DeliveryProgress({ campaignId }: { campaignId: number }) {
  const { status, connected } = useDelivery(campaignId)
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
          <Channel name="SMS" counts={status.sms} />
          <Channel name="Email" counts={status.email} />
          <p className="text-xs text-muted-foreground">
            Skipped: the person withdrew permission after the approval. Failed: the provider refused the message, or did not
            answer after several attempts.
          </p>
        </>
      )}
    </div>
  )
}

function Channel({ name, counts }: { name: string; counts: ChannelCounts }) {
  const total = states.reduce((sum, state) => sum + counts[state.name], 0)
  const summary = states.map((state) => `${counts[state.name]} ${state.label.toLowerCase()}`).join(', ')
  return (
    <section aria-label={`${name} delivery`}>
      <div className="flex items-baseline justify-between">
        <h3 className="font-medium">{name}</h3>
        <span className="text-muted-foreground tabular-nums">
          {number.format(total - counts.pending)} of {number.format(total)} finished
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
        {states.map((state) => (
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
