import { createServerFn } from '@tanstack/react-start'
import { notFound, redirect } from '@tanstack/react-router'
import { normalizePage, normalizeProcedureSearch, recordId, normalizeRunSearch } from './search'
import { currentUser, requireAdmin } from './server/auth.server'
import * as catalog from './server/catalog.server'

export const session = createServerFn().handler(async () => ({ username: requireAdmin() }))

export const guest = createServerFn().handler(async () => {
  if (currentUser()) throw redirect({ to: '/' })
})

export const loadOverview = createServerFn().handler(async () => {
  requireAdmin()
  return catalog.overview()
})

export const loadActivity = createServerFn().handler(async () => {
  requireAdmin()
  return catalog.recentRuns()
})

export const loadProcedures = createServerFn().validator(normalizeProcedureSearch).handler(async ({ data }) => {
  requireAdmin()
  return catalog.procedures(data.q, data.page)
})

export const loadVersions = createServerFn().validator(
  (data: { id: string; page: number }) => ({ id: recordId(data?.id), page: normalizePage(data).page }),
).handler(async ({ data }) => {
  requireAdmin()
  const result = data.id && await catalog.versions(data.id, data.page)
  if (!result) throw notFound()
  return result
})

export const loadVersion = createServerFn().validator(recordId).handler(async ({ data }) => {
  requireAdmin()
  const result = data && await catalog.version(data)
  if (!result) throw notFound()
  return result
})

export const loadRuns = createServerFn().validator(normalizeRunSearch).handler(async ({ data }) => {
  requireAdmin()
  return catalog.runs(data)
})

export const loadRun = createServerFn().validator(recordId).handler(async ({ data }) => {
  requireAdmin()
  const result = data && await catalog.run(data)
  if (!result) throw notFound()
  return result
})
