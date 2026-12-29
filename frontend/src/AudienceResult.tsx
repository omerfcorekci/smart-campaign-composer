import type { AudiencePreview } from './api'
import { Card, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { describeCondition } from './describeCondition'

const number = new Intl.NumberFormat('en')

export function AudienceResult({ preview }: { preview: AudiencePreview }) {
  const { rule, reach } = preview
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>Audience</h2>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-5">
        <dl className="grid grid-cols-3 gap-4">
          <Count label="Matched" value={reach.matched} />
          <Count label="Can get SMS" value={reach.sms} />
          <Count label="Can get email" value={reach.email} />
        </dl>

        <div>
          <h3 className="font-medium">Users who match all of these</h3>
          <ul className="mt-2 list-disc space-y-1 pl-5">
            {rule.conditions.map((condition, index) => (
              <li key={index}>{describeCondition(condition)}</li>
            ))}
          </ul>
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
