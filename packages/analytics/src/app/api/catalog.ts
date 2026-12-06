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
import { readProcedureAccess } from '@/features/manage-procedure-access/index.server'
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
    const access = await readProcedureAccess(connection, result.procedure.slug)
    return { ...result, access }
  })

export const loadVersion = createServerFn()
  .validator(recordId)
  .handler(async ({ data }) => {
    const username = requireAdmin()
    const result = data && (await catalog.inspectVersion(data))
    if (!result) throw notFound()
    return { ...result, canPublish: Boolean(publisherConnection(username)) }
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
