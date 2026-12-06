import { createFileRoute } from '@tanstack/react-router'
import { pageSearch } from '@/entities/catalog'
import { ProcedurePage } from '@/pages/procedure'
import { loadAgentTokens } from '../api/agent-tokens'
import { loadProcedureGrants, loadVersions } from '../api/catalog'
import { mutateProcedureAccess } from '../api/procedure-access.server'

export const Route = createFileRoute('/_admin/procedures/$procedureId')({
  server: {
    handlers: {
      PUT: ({ request, params }) =>
        mutateProcedureAccess(request, params.procedureId),
      DELETE: ({ request, params }) =>
        mutateProcedureAccess(request, params.procedureId),
    },
  },
  validateSearch: pageSearch,
  loaderDeps: ({ search }) => search,
  loader: ({ params, deps }) =>
    loadVersions({ data: { id: params.procedureId, page: deps.page } }),
  component: Procedure,
})

function Procedure() {
  const result = Route.useLoaderData()
  const { procedure, rows, hasMore } = result
  return (
    <ProcedurePage
      page={Route.useSearch().page}
      params={Route.useParams()}
      procedure={procedure}
      rows={rows}
      hasMore={hasMore}
      access={'access' in result ? result.access : undefined}
      secrets={'secrets' in result ? result.secrets : undefined}
      canDelete={'access' in result}
      loadGrants={(cursor) =>
        loadProcedureGrants({ data: { id: procedure.id, cursor } })
      }
      loadTokens={(cursor) => loadAgentTokens({ data: cursor })}
    />
  )
}
