import { createFileRoute, type SearchSchemaInput } from '@tanstack/react-router'
import { recordId } from '@/entities/catalog'
import { procedureSlug } from '@/features/manage-procedure-secrets'
import { AgentTokensPage } from '@/pages/agent-tokens'
import { loadAgentTokens } from '../api/agent-tokens'
import { mutateAgentTokens } from '../api/agent-tokens.server'

export const Route = createFileRoute('/_admin/agent-tokens')({
  validateSearch: (
    search: {
      cursor?: string
      procedure?: string
      version?: string
    } & SearchSchemaInput,
  ) => ({
    cursor: recordId(search.cursor) ?? '',
    procedure: procedureSlug(search.procedure) ?? '',
    version: recordId(search.version) ?? '',
  }),
  loaderDeps: ({ search }) => ({ cursor: search.cursor }),
  loader: ({ deps }) => loadAgentTokens({ data: deps.cursor }),
  server: {
    handlers: {
      POST: ({ request }) => mutateAgentTokens(request, 'issue'),
      DELETE: ({ request }) => mutateAgentTokens(request, 'revoke'),
    },
  },
  component: AgentTokens,
})

function AgentTokens() {
  const { cursor, procedure, version } = Route.useSearch()
  return (
    <AgentTokensPage
      key={`${cursor}/${procedure}/${version}`}
      cursor={cursor}
      procedure={procedure}
      version={version}
      result={Route.useLoaderData()}
    />
  )
}
