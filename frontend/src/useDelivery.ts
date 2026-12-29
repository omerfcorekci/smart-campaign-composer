import { useEffect, useState } from 'react'
import { type DeliveryStatus, isFinished } from './api'

const RETRY_MS = 3000

/** Follows the delivery of a campaign live until every message is finished. */
export function useDelivery(campaignId: number) {
  const [status, setStatus] = useState<DeliveryStatus>()
  const [connected, setConnected] = useState(true)

  useEffect(() => {
    let source: EventSource
    let retry: ReturnType<typeof setTimeout>

    function connect() {
      source = new EventSource(`/api/campaigns/${campaignId}/events`)
      source.addEventListener('status', (event: MessageEvent<string>) => {
        const next: DeliveryStatus = JSON.parse(event.data)
        setStatus(next)
        setConnected(true)
        if (isFinished(next)) source.close() // or the browser would connect again
      })
      source.onerror = () => {
        setConnected(false)
        // After a lost connection the browser tries again by itself. After an
        // error status, such as 502 while the API restarts, it gives up.
        if (source.readyState === EventSource.CLOSED) retry = setTimeout(connect, RETRY_MS)
      }
    }

    connect()
    return () => {
      clearTimeout(retry)
      source.close()
    }
  }, [campaignId])

  return { status, connected }
}
