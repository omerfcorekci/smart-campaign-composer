import { useQuery } from '@tanstack/react-query'
import { type ApprovedCampaign, listCampaigns } from './api'
import { Card, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { DeliveryProgress } from './DeliveryProgress'

const number = new Intl.NumberFormat('en')
const date = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

export function CampaignsPage({ selectedId }: { selectedId?: number }) {
  const campaigns = useQuery({ queryKey: ['campaigns'], queryFn: listCampaigns, refetchInterval: 5000 })
  const selected = campaigns.data?.find((campaign) => campaign.id === selectedId) ?? campaigns.data?.[0]

  if (campaigns.isPending) return <p className="text-muted-foreground">Loading campaigns…</p>
  if (!campaigns.data) {
    return (
      <p role="alert" className="text-destructive">
        {campaigns.error?.message}
      </p>
    )
  }
  if (!selected) return <p className="text-muted-foreground">No campaign has been approved yet.</p>

  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle>
            <h2>Delivery of campaign {selected.id}</h2>
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-5">
          <p lang="tr">{selected.brief}</p>
          <DeliveryProgress key={selected.id} campaignId={selected.id} />
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>
            <h2>Sent campaigns</h2>
          </CardTitle>
        </CardHeader>
        <CardContent>
          <ul className="divide-y">
            {campaigns.data.map((campaign) => (
              <li key={campaign.id}>
                <a
                  href={`#/campaigns/${campaign.id}`}
                  aria-current={campaign === selected ? 'true' : undefined}
                  className="-mx-2 block rounded-lg px-2 py-3 hover:bg-muted aria-[current]:bg-muted"
                >
                  <span className="line-clamp-1" lang="tr">
                    {campaign.brief}
                  </span>
                  <span className="mt-1 flex justify-between gap-4 text-muted-foreground tabular-nums">
                    <span>{date.format(new Date(campaign.approved_at))}</span>
                    <span>{progress(campaign)}</span>
                  </span>
                </a>
              </li>
            ))}
          </ul>
        </CardContent>
      </Card>
    </>
  )
}

function progress({ status }: ApprovedCampaign): string {
  const channels = [status.sms, status.email]
  const waiting = channels.reduce((sum, counts) => sum + counts.pending, 0)
  const sent = channels.reduce((sum, counts) => sum + counts.sent, 0)
  return waiting > 0 ? `${number.format(waiting)} waiting` : `${number.format(sent)} sent`
}
