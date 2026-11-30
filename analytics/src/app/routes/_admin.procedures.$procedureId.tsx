import { createFileRoute } from '@tanstack/react-router'
import { pageSearch } from '@/entities/catalog'
import { ProcedurePage } from '@/pages/procedure'
import { loadVersions } from '../api/catalog'

export const Route = createFileRoute('/_admin/procedures/$procedureId')({
  validateSearch: pageSearch,
  loaderDeps: ({ search }) => search,
  loader: ({ params, deps }) =>
    loadVersions({ data: { id: params.procedureId, page: deps.page } }),
  component: Procedure,
})

function Procedure() {
  const { procedure, rows, hasMore } = Route.useLoaderData()
  return (
    <ProcedurePage
      page={Route.useSearch().page}
      params={Route.useParams()}
      procedure={procedure}
      rows={rows}
      hasMore={hasMore}
    />
  )
}
