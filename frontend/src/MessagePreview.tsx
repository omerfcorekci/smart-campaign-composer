import type { Content } from './api'

/** An invented person. Each real message uses the recipient's own values. */
const example: Record<string, string> = { first_name: 'Zeynep', last_name: 'Yılmaz', city: 'İstanbul' }

const fill = (text: string) => text.replace(/\{\{([a-z_]+)\}\}/g, (match, name: string) => example[name] ?? match)

export function MessagePreview({ content, language }: { content: Content; language: string }) {
  return (
    <section aria-label="Preview" className="space-y-3 rounded-lg border bg-muted p-4" lang={language}>
      <h3 className="font-medium" lang="en">
        Preview for {example.first_name} {example.last_name}
      </h3>
      <p className="w-fit max-w-prose rounded-xl bg-card px-3 py-2 break-words whitespace-pre-wrap">{fill(content.sms)}</p>
      <div className="rounded-lg bg-card px-3 py-2">
        <p className="font-medium break-words">{fill(content.email_subject)}</p>
        <p className="mt-2 break-words whitespace-pre-wrap">{fill(content.email_body)}</p>
      </div>
    </section>
  )
}
