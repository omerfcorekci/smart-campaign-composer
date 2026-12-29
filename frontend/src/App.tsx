import { useQuery } from '@tanstack/react-query'
import { fetchReadiness } from './api'
import { CampaignsPage } from './CampaignsPage'
import { ComposePage } from './ComposePage'
import { useHash } from './useHash'

export function App() {
  const hash = useHash()
  const onCampaigns = hash.startsWith('#/campaigns')
  const readiness = useQuery({
    queryKey: ['readiness'],
    queryFn: fetchReadiness,
    refetchInterval: 5000,
  })
  const backendDown = readiness.isError || readiness.data === false

  return (
    <main className="mx-auto max-w-3xl space-y-6 px-4 py-10">
      <header className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-2">
        <h1 className="text-2xl font-semibold">Smart Campaign Composer</h1>
        <nav className="flex gap-4 text-sm">
          <NavLink href="#/" active={!onCampaigns}>
            New campaign
          </NavLink>
          <NavLink href="#/campaigns" active={onCampaigns}>
            Sent campaigns
          </NavLink>
        </nav>
      </header>

      {backendDown && (
        <p role="status" className="text-sm text-destructive">
          Backend is unavailable
        </p>
      )}

      {/* Stays in place while hidden, so looking at a campaign loses no draft. */}
      <div hidden={onCampaigns}>
        <ComposePage />
      </div>
      {onCampaigns && <CampaignsPage selectedId={Number(hash.split('/')[2]) || undefined} />}
    </main>
  )
}

function NavLink({ href, active, children }: { href: string; active: boolean; children: string }) {
  return (
    <a
      href={href}
      aria-current={active ? 'page' : undefined}
      className="text-muted-foreground underline-offset-4 hover:underline aria-[current]:font-medium aria-[current]:text-foreground"
    >
      {children}
    </a>
  )
}
