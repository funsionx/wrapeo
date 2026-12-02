import { createFileRoute, type SearchSchemaInput } from '@tanstack/react-router'
import { recordId } from '@/entities/catalog'
import { AgentTokensPage } from '@/pages/agent-tokens'
import { loadAgentTokens } from '../api/agent-tokens'
import { mutateAgentTokens } from '../api/agent-tokens.server'

export const Route = createFileRoute('/_admin/agent-tokens')({
  validateSearch: (search: { cursor?: string } & SearchSchemaInput) => ({
    cursor: recordId(search.cursor) ?? '',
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
  const { cursor } = Route.useSearch()
  return (
    <AgentTokensPage
      key={cursor}
      cursor={cursor}
      result={Route.useLoaderData()}
    />
  )
}
