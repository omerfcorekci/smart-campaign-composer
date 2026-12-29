const dateTime = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

export const formatTime = (time: string | Date) => dateTime.format(new Date(time))

export const isFuture = (time: string | Date | null): time is string | Date => time !== null && new Date(time) > new Date()

/** The value of a datetime-local input, which is in the browser's time zone. */
export function toInputValue(time: Date): string {
  const local = new Date(time.getTime() - time.getTimezoneOffset() * 60_000)
  return local.toISOString().slice(0, 'yyyy-mm-ddThh:mm'.length)
}
