import { createFileRoute } from '@tanstack/react-router'
import { runSearch } from '@/entities/catalog'
import { RunsPage } from '@/pages/runs'
import { loadRuns } from '../api/catalog'

export const Route = createFileRoute('/_admin/runs/')({
  validateSearch: runSearch,
  loaderDeps: ({ search }) => search,
  loader: ({ deps }) => loadRuns({ data: deps }),
  component: Runs,
})

function Runs() {
  const { rows, hasMore } = Route.useLoaderData()
  return <RunsPage search={Route.useSearch()} rows={rows} hasMore={hasMore} />
}
