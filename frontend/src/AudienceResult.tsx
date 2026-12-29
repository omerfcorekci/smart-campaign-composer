import type { Segment } from './api'
import { Card, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { describeCondition } from './describeCondition'

const number = new Intl.NumberFormat('en')

const segmentLabels: Record<Segment['name'], string> = {
  main: 'Main audience',
  earlier_buyers: 'Bought earlier in this period, then added to the cart again',
}

type Props = {
  segments: Segment[]
  selected: Segment
  onSelect: (segment: Segment) => void
}

export function AudienceResult({ segments, selected, onSelect }: Props) {
  const { rule, reach } = selected
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>Audience</h2>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-5">
        {segments.length > 1 && (
          <fieldset>
            <legend className="font-medium">Who should get this campaign?</legend>
            <div className="mt-2 grid gap-2 sm:grid-cols-2">
              {segments.map((segment) => (
                <label
                  key={segment.name}
                  className="flex cursor-pointer items-start gap-2 rounded-lg border p-3 has-checked:border-primary"
                >
                  <input
                    type="radio"
                    name="segment"
                    className="mt-1 accent-primary"
                    checked={segment === selected}
                    onChange={() => onSelect(segment)}
                  />
                  <span>
                    {segmentLabels[segment.name]}
                    <span className="block text-muted-foreground">{number.format(segment.reach.matched)} users</span>
                  </span>
                </label>
              ))}
            </div>
          </fieldset>
        )}

        <dl className="grid grid-cols-3 gap-4">
          <Count label="Matched" value={reach.matched} />
          <Count label="Can get SMS" value={reach.sms} />
          <Count label="Can get email" value={reach.email} />
        </dl>

        <div>
          <h3 className="font-medium">
            {rule.any_of.length === 1 ? 'Users who match all of these' : 'Users who match at least one of these groups'}
          </h3>
          {rule.any_of.map((group, index) => (
            <div key={index}>
              {index > 0 && <p className="mt-2 text-muted-foreground">or</p>}
              <ul className="mt-2 list-disc space-y-1 pl-5">
                {group.all_of.map((condition, conditionIndex) => (
                  <li key={conditionIndex}>{describeCondition(condition)}</li>
                ))}
              </ul>
            </div>
          ))}
        </div>

        {rule.unsupported.length > 0 && (
          <div>
            <h3 className="font-medium text-destructive">Not included in the rule</h3>
            <ul className="mt-2 list-disc space-y-1 pl-5">
              {rule.unsupported.map((part, index) => (
                <li key={index}>{part}</li>
              ))}
            </ul>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function Count({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex flex-col-reverse justify-end">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="text-2xl font-semibold tabular-nums">{number.format(value)}</dd>
    </div>
  )
}
