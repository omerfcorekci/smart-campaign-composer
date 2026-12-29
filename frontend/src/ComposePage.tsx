import { useMutation, useQuery } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { AudienceResult } from './AudienceResult'
import { ContentEditor } from './ContentEditor'
import { fetchLanguageModel, previewAudience, type Segment } from './api'
import { Button } from './components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { Textarea } from './components/ui/textarea'

const MAX_BRIEF_LENGTH = 2000

const SAMPLE_BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

export function ComposePage() {
  const [brief, setBrief] = useState('')
  const [selected, setSelected] = useState<Segment>()
  const model = useQuery({ queryKey: ['language-model'], queryFn: fetchLanguageModel, staleTime: Infinity })
  const audience = useMutation({
    mutationFn: previewAudience,
    onSuccess: (segments) => setSelected(segments[0]),
  })

  function changeBrief(text: string) {
    setBrief(text)
    audience.reset() // The old audience does not belong to the new text.
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    audience.mutate(brief)
  }

  return (
    <div className="space-y-6">
      {model.data === 'mock' && (
        <p className="rounded-lg border bg-muted px-3 py-2 text-sm">
          This app runs without a Claude API key. A mock model stands in for Claude and only knows a few Turkish keywords.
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
          <ContentEditor key={selected.name} brief={brief} segment={selected} />
        </>
      )}
    </div>
  )
}
