import { useQuery } from '@tanstack/react-query'
import { fetchInfo } from './api'

/**
 * Facts from the server, among them its clock. The clock and the time zone of
 * this computer may be wrong, so nothing here uses them.
 */
export function useServerInfo() {
  return useQuery({ queryKey: ['info'], queryFn: fetchInfo, refetchInterval: 30_000 }).data
}

/** Writes a moment as people in the given time zone read it. */
export function formatTime(moment: string, timeZone: string | undefined): string {
  if (!timeZone) return '…'
  return new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short', timeZone }).format(new Date(moment))
}

/** Writes a wall clock time such as "2027-01-02T09:00", which has no time zone. */
export const formatWallClock = (time: string) => formatTime(`${time}Z`, 'UTC')

/** "Europe/Istanbul" is "Istanbul". */
export const cityOf = (timeZone: string) => timeZone.split('/').at(-1)!.replaceAll('_', ' ')
