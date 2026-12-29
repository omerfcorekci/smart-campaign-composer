import type { Campaign, Content, ContentField, Problem } from './api'
import { Input } from './components/ui/input'
import { Label } from './components/ui/label'
import { Textarea } from './components/ui/textarea'
import { longestLength } from './longestLength'

const fields: { name: ContentField; label: string }[] = [
  { name: 'sms', label: 'SMS' },
  { name: 'email_subject', label: 'Email subject' },
  { name: 'email_body', label: 'Email body' },
]

type Props = {
  campaign: Campaign
  language: string
  text: Content
  problems: Problem[]
  readOnly: boolean
  onChange: (text: Content) => void
}

/** The three fields of one text, with their character counts. */
export function TextFields({ campaign, language, text, problems, readOnly, onChange }: Props) {
  return fields.map(({ name, label }) => {
    const value = text[name]
    const length = longestLength(value, campaign.longest_values)
    const limit = campaign.character_limit[name]
    const tooLong = length > limit
    const own = problems.filter((problem) => problem.field === name)
    const shared = {
      id: name,
      value,
      // Read-only instead of disabled, so the text stays readable while it grows.
      readOnly,
      'aria-invalid': tooLong || own.length > 0,
      'aria-describedby': `${name}-notes`,
      lang: language,
    }
    const change = (next: string) => onChange({ ...text, [name]: next })
    return (
      <div key={name} className="space-y-2">
        <Label htmlFor={name}>{label}</Label>
        {name === 'email_subject' ? (
          <Input {...shared} onChange={(event) => change(event.target.value)} />
        ) : (
          <Textarea {...shared} onChange={(event) => change(event.target.value)} />
        )}
        <div id={`${name}-notes`} className="flex justify-between gap-4 text-xs text-muted-foreground">
          <ul className="text-destructive">
            {own.map((problem) => (
              <li key={problem.message}>{problem.message}</li>
            ))}
          </ul>
          <span className={tooLong ? 'whitespace-nowrap text-destructive' : 'whitespace-nowrap'}>
            {value.includes('{{') && 'up to '}
            {length} / {limit} characters
          </span>
        </div>
      </div>
    )
  })
}
