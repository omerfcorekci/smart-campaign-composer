import { useMutation, useQuery } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { AudienceResult } from './AudienceResult'
import { ContentEditor } from './ContentEditor'
import { fetchReadiness, previewAudience, type Segment } from './api'
import { Button } from './components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { Textarea } from './components/ui/textarea'

const MAX_BRIEF_LENGTH = 2000

const SAMPLE_BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

export function App() {
  const [brief, setBrief] = useState('')
  const [selected, setSelected] = useState<Segment>()
  const audience = useMutation({
    mutationFn: previewAudience,
    onSuccess: (segments) => setSelected(segments[0]),
  })
  const readiness = useQuery({
    queryKey: ['readiness'],
    queryFn: fetchReadiness,
    refetchInterval: 5000,
  })
  const backendDown = readiness.isError || readiness.data === false

  function changeBrief(text: string) {
    setBrief(text)
    audience.reset() // The old audience does not belong to the new text.
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    audience.mutate(brief)
  }

  return (
    <main className="mx-auto max-w-3xl space-y-6 px-4 py-10">
      <h1 className="text-2xl font-semibold">Smart Campaign Composer</h1>

      {backendDown && (
        <p role="status" className="text-sm text-destructive">
          Backend is unavailable
        </p>
      )}

      <Card>
        <CardHeader>
          <CardTitle>
            <label htmlFor="brief">Campaign brief</label>
          </CardTitle>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="space-y-3">
            <Textarea
              id="brief"
              value={brief}
              onChange={(event) => changeBrief(event.target.value)}
              maxLength={MAX_BRIEF_LENGTH}
              placeholder={SAMPLE_BRIEF}
              className="min-h-28"
              lang="tr"
            />
            <div className="flex flex-wrap items-center gap-2">
              <Button type="submit" disabled={brief.trim() === '' || audience.isPending}>
                {audience.isPending ? 'Finding audience…' : 'Find audience'}
              </Button>
              <Button type="button" variant="ghost" onClick={() => changeBrief(SAMPLE_BRIEF)}>
                Use the sample brief
              </Button>
              <span className="ml-auto text-xs whitespace-nowrap text-muted-foreground tabular-nums">
                {brief.length} / {MAX_BRIEF_LENGTH}
              </span>
            </div>
          </form>
        </CardContent>
      </Card>

      {audience.isError && (
        <p role="alert" className="text-sm text-destructive">
          {audience.error.message}
        </p>
      )}
      {audience.data && selected && (
        <>
          <AudienceResult segments={audience.data} selected={selected} onSelect={setSelected} />
          {/* Another segment is another campaign, so the editor starts over. */}
          <ContentEditor key={selected.name} brief={brief} rule={selected.rule} />
        </>
      )}
    </main>
  )
}
