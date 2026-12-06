import { notFound } from '@tanstack/react-router'
import { createServerFn } from '@tanstack/react-start'
import {
  normalizePage,
  normalizeProcedureSearch,
  normalizeRunSearch,
  recordId,
} from '@/entities/catalog'
import * as catalog from '@/entities/catalog/index.server'
import { requireAdmin } from '@/features/admin-session/index.server'
import {
  grantCursor,
  readProcedureAccess,
} from '@/features/manage-procedure-access/index.server'
import { readAdminSecrets } from '@/features/manage-procedure-secrets/index.server'
import { publisherConnection } from '@/features/publish-candidate/index.server'
import { agentAdminConnection } from '@/shared/config/core.server'

export const loadOverview = createServerFn().handler(async () => {
  requireAdmin()
  return catalog.overview()
})

export const loadActivity = createServerFn().handler(async () => {
  requireAdmin()
  return catalog.recentRuns()
})

export const loadProcedures = createServerFn()
  .validator(normalizeProcedureSearch)
  .handler(async ({ data }) => {
    requireAdmin()
    return catalog.procedures(data.q, data.page)
  })

export const loadVersions = createServerFn()
  .validator((data: { id: string; page: number }) => ({
    id: recordId(data?.id),
    page: normalizePage(data).page,
  }))
  .handler(async ({ data }) => {
    const username = requireAdmin()
    const result = data.id && (await catalog.versions(data.id, data.page))
    if (!result) throw notFound()
    const connection = agentAdminConnection(username)
    if (!connection) return result
    const { slug, active_version_id } = result.procedure
    const [access, secrets] = await Promise.all([
      readProcedureAccess(connection, slug),
      active_version_id
        ? readAdminSecrets(connection, slug, active_version_id)
        : undefined,
    ])
    return { ...result, access, secrets }
  })

export const loadVersion = createServerFn()
  .validator(recordId)
  .handler(async ({ data }) => {
    const username = requireAdmin()
    const result = data && (await catalog.inspectVersion(data))
    if (!result) throw notFound()
    const connection = agentAdminConnection(username)
    const secrets = connection
      ? await readAdminSecrets(
          connection,
          result.version.slug,
          result.version.id,
        )
      : undefined
    return {
      ...result,
      canPublish: Boolean(publisherConnection(username)),
      secrets,
    }
  })

export const loadRuns = createServerFn()
  .validator(normalizeRunSearch)
  .handler(async ({ data }) => {
    requireAdmin()
    return catalog.runs(data)
  })

export const loadRun = createServerFn()
  .validator(recordId)
  .handler(async ({ data }) => {
    requireAdmin()
    const result = data && (await catalog.run(data))
    if (!result) throw notFound()
    return result
  })

export const loadProcedureGrants = createServerFn()
  .validator((data: { id: string; cursor: string }) => ({
    id: recordId(data?.id),
    cursor: grantCursor(data?.cursor),
  }))
  .handler(async ({ data }) => {
    const connection = agentAdminConnection(requireAdmin())
    if (!connection) return { error: 'forbidden' as const }
    if (!data.id || !data.cursor) return { error: 'invalid' as const }
    const slug = await catalog.procedureSlug(data.id)
    return slug
      ? readProcedureAccess(connection, slug, data.cursor)
      : { error: 'missing' as const }
  })
