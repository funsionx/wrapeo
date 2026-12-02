import { notFound } from '@tanstack/react-router'
import { createServerFn } from '@tanstack/react-start'
import { recordId } from '@/entities/catalog'
import { requireAdmin } from '@/features/admin-session/index.server'
import { listAgentTokens } from '@/features/manage-agent-tokens/index.server'
import { agentAdminConnection } from '@/shared/config/core.server'

export const loadAgentTokens = createServerFn()
  .validator((cursor: string) => recordId(cursor) ?? '')
  .handler(async ({ data }) => {
    const connection = agentAdminConnection(requireAdmin())
    if (!connection) throw notFound()
    return listAgentTokens(connection, data)
  })
