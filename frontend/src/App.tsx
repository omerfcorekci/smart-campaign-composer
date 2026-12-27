import { useQuery } from '@tanstack/react-query'

async function fetchReadiness(): Promise<boolean> {
  const response = await fetch('/api/readyz')
  return response.ok
}

export function App() {
  const readiness = useQuery({
    queryKey: ['readiness'],
    queryFn: fetchReadiness,
    refetchInterval: 5000,
  })

  let status = 'Checking the backend…'
  if (readiness.isError || readiness.data === false) status = 'Backend is unavailable'
  else if (readiness.data) status = 'Backend is ready'

  return (
    <main className="mx-auto max-w-3xl p-8">
      <h1 className="text-2xl font-semibold">Smart Campaign Composer</h1>
      <p role="status" className="mt-4 text-sm text-neutral-600">
        {status}
      </p>
    </main>
  )
}
