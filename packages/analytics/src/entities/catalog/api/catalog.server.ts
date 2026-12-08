import { Pool, type QueryResultRow } from 'pg'
import type {
  CatalogCounts,
  Procedure,
  ProcedureCard,
  Run,
  RunSummary,
  Version,
  VersionInspection,
  VersionSummary,
} from '../model/records'
import {
  maxPage,
  type normalizeRunSearch,
  pageSize,
  recordId,
} from '../model/search'

let pool: Pool | undefined

function connection() {
  if (pool) return pool
  const connectionString = process.env.WRAPEO_ANALYTICS_DATABASE_URL
  if (!connectionString)
    throw new Error('The Analytics database is unavailable.')
  pool = new Pool({
    connectionString,
    max: 6,
    connectionTimeoutMillis: 2000,
    query_timeout: 5000,
    statement_timeout: 4000,
    application_name: 'wrapeo_analytics',
  })
  pool.on('error', () =>
    console.error('Analytics lost an idle database connection.'),
  )
  return pool
}

async function query<Row extends QueryResultRow>(
  sql: string,
  values: unknown[] = [],
) {
  try {
    return (await connection().query<Row>(sql, values)).rows
  } catch {
    console.error('Analytics database query failed.')
    throw new Error('The Analytics database is unavailable.')
  }
}

const procedureColumns =
  'p.id, p.slug, p.active_version_id, p.protected, p.protection_enabled'
const versionColumns =
  'v.id, v.procedure_id, v.slug, v.parent_version_id, v.content_digest, v.created_at, v.is_active, v.uses_credentials'
const runColumns =
  'r.id, r.version_id, r.procedure_id, r.slug, r.executor_kind, r.status, r.started_at, r.deadline_at, r.finished_at, r.queued_at'
const submittedAt = 'COALESCE(queued_at, started_at)'

export async function databaseReady() {
  await query(`
    SELECT ${procedureColumns}, ${versionColumns}, v.manifest, v.source,
           ${runColumns}, r.input, r.output, r.error
    FROM analytics_procedures_v1 p
    CROSS JOIN analytics_versions_v1 v CROSS JOIN analytics_runs_v1 r LIMIT 0
  `)
}

function pageOf<Row>(rows: Row[], page: number) {
  return {
    rows: rows.slice(0, pageSize),
    hasMore: page < maxPage && rows.length > pageSize,
  }
}

function literalSubstring(q: string) {
  return `%${q.replace(/[\\%_]/g, '\\$&')}%`
}

export async function overview() {
  const [counts] = await query<CatalogCounts>(`
    SELECT (SELECT count(*) FROM analytics_procedures_v1)::text AS procedures,
      (SELECT count(*) FROM analytics_versions_v1)::text AS versions,
      count(*) FILTER (WHERE status = 'queued')::text AS queued,
      count(*) FILTER (WHERE status = 'running' AND deadline_at > now())::text AS running,
      count(*) FILTER (WHERE started_at >= now() - interval '24 hours')::text AS runs_24h,
      count(*) FILTER (WHERE status IN ('failed', 'unknown') AND COALESCE(started_at, finished_at) >= now() - interval '24 hours')::text AS attention_24h
    FROM analytics_runs_v1
    WHERE status IN ('queued', 'running') OR COALESCE(started_at, finished_at) >= now() - interval '24 hours'
  `)
  return counts
}

export function recentRuns() {
  return query<RunSummary>(`
    SELECT ${runColumns} FROM analytics_runs_v1 r
    ORDER BY ${submittedAt} DESC, id DESC LIMIT 8
  `)
}

export async function procedures(q: string, page: number) {
  const rows = await query<ProcedureCard>(
    `
    SELECT ${procedureColumns},
           v.manifest::jsonb ->> 'description' AS description
    FROM analytics_procedures_v1 p
    LEFT JOIN analytics_versions_v1 v ON v.id = p.active_version_id
    WHERE ($1 = '' OR p.slug ILIKE $2)
    ORDER BY p.slug, p.id LIMIT $3 OFFSET $4
  `,
    [q, literalSubstring(q), pageSize + 1, (page - 1) * pageSize],
  )
  return pageOf(rows, page)
}

export async function versions(procedureId: string, page: number) {
  const [procedure] = await query<Procedure>(
    `SELECT ${procedureColumns} FROM analytics_procedures_v1 p WHERE id = $1`,
    [procedureId],
  )
  if (!procedure) return null
  const rows = await query<VersionSummary>(
    `
    SELECT ${versionColumns} FROM analytics_versions_v1 v WHERE procedure_id = $1
    ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3
  `,
    [procedureId, pageSize + 1, (page - 1) * pageSize],
  )
  return { procedure, ...pageOf(rows, page) }
}

export async function version(id: string): Promise<Version | null> {
  const [row] = await query<Version>(
    `
    SELECT ${versionColumns}, manifest, source FROM analytics_versions_v1 v WHERE id = $1
  `,
    [id],
  )
  return row ?? null
}

export async function runs({
  q,
  status,
  from,
  to,
  version: versionId,
  page,
}: ReturnType<typeof normalizeRunSearch>) {
  const rows = await query<RunSummary>(
    `
    SELECT ${runColumns} FROM analytics_runs_v1 r
    WHERE ($1 = '' OR slug ILIKE $2 OR id = $3::uuid
      OR version_id = $3::uuid OR procedure_id = $3::uuid)
      AND ($4 = '' OR status = $4)
      AND ($5::date IS NULL OR ${submittedAt} >= ($5::date::timestamp AT TIME ZONE 'UTC'))
      AND ($6::date IS NULL OR ${submittedAt} < (($6::date + 1)::timestamp AT TIME ZONE 'UTC'))
      AND ($7::uuid IS NULL OR version_id = $7::uuid)
    ORDER BY ${submittedAt} DESC, id DESC LIMIT $8 OFFSET $9
  `,
    [
      q,
      literalSubstring(q),
      recordId(q),
      status,
      from || null,
      to || null,
      versionId || null,
      pageSize + 1,
      (page - 1) * pageSize,
    ],
  )
  return pageOf(rows, page)
}

export async function run(id: string): Promise<Run | null> {
  const [row] = await query<Run>(
    `
    SELECT ${runColumns}, input, output, error FROM analytics_runs_v1 r WHERE id = $1
  `,
    [id],
  )
  return row ?? null
}

export async function inspectVersion(
  id: string,
): Promise<VersionInspection | null> {
  const record = await version(id)
  if (!record) return null

  const [recentRuns, [example]] = await Promise.all([
    query<RunSummary>(
      `SELECT ${runColumns} FROM analytics_runs_v1 r
       WHERE r.version_id = $1 ORDER BY ${submittedAt} DESC, id DESC LIMIT 3`,
      [id],
    ),
    query<NonNullable<VersionInspection['example']>>(
      `SELECT id, input, output FROM analytics_runs_v1
       WHERE version_id = $1 AND status = 'succeeded'
       ORDER BY started_at DESC, id DESC LIMIT 1`,
      [id],
    ),
  ])
  return { version: record, recentRuns, example: example ?? null }
}

export async function versionSlug(id: string): Promise<string | null> {
  const [row] = await query<{ slug: string }>(
    'SELECT slug FROM analytics_versions_v1 v WHERE id = $1',
    [id],
  )
  return row?.slug ?? null
}

export async function procedureSlug(id: string): Promise<string | null> {
  const [row] = await query<{ slug: string }>(
    'SELECT slug FROM analytics_procedures_v1 WHERE id = $1',
    [id],
  )
  return row?.slug ?? null
}
