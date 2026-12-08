import { createFileRoute } from '@tanstack/react-router'
import { procedureSearch } from '@/entities/catalog'
import { ProceduresPage } from '@/pages/procedures'
import { loadProcedures } from '../api/catalog'

export const Route = createFileRoute('/_admin/procedures/')({
  validateSearch: procedureSearch,
  loaderDeps: ({ search }) => search,
  loader: ({ deps }) => loadProcedures({ data: deps }),
  component: Procedures,
})

function Procedures() {
  const { rows, hasMore } = Route.useLoaderData()
  const { canManageAgentTokens } = Route.useRouteContext()
  return (
    <ProceduresPage
      search={Route.useSearch()}
      rows={rows}
      hasMore={hasMore}
      canDelete={canManageAgentTokens}
    />
  )
}
