import { createFileRoute } from '@tanstack/react-router'
import { mutateAgentTokens } from '../api/agent-tokens.server'

export const Route = createFileRoute('/api/revoked-agent-tokens')({
  server: {
    handlers: {
      DELETE: ({ request }) => mutateAgentTokens(request, 'clear-revoked'),
    },
  },
})
