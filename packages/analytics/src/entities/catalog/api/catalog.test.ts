import { afterEach, beforeEach, expect, test, vi } from 'vitest'

const database = vi.hoisted(() => ({
  connect: vi.fn(),
  query: vi.fn(),
  on: vi.fn(),
}))

vi.mock('pg', () => ({
  Pool: class {
    constructor(config: unknown) {
      database.connect(config)
    }
    on = database.on
    query = database.query
  },
}))

const id = 'a0000000-0000-0000-0000-000000000001'
const procedure = {
  id,
  slug: 'weather',
  active_version_id: null,
  protected: false,
}
const counts = {
  procedures: '1',
  versions: '2',
  queued: '0',
  running: '0',
  runs_24h: '3',
  attention_24h: '1',
}

beforeEach(() => {
  vi.resetModules()
  vi.resetAllMocks()
  vi.stubEnv(
    'WRAPEO_ANALYTICS_DATABASE_URL',
    'postgresql://db.example.test/wrapeo',
  )
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllEnvs()
})

test('checks all three versioned views and reuses the bounded read pool', async () => {
  const catalog = await import('./catalog.server')
  database.query
    .mockResolvedValueOnce({ rows: [] })
    .mockResolvedValueOnce({ rows: [counts] })
    .mockResolvedValueOnce({ rows: [{ id }] })
  await catalog.databaseReady()
  expect(await catalog.overview()).toEqual(counts)
  expect(await catalog.recentRuns()).toEqual([{ id }])
  const [health, overview, recent] = database.query.mock.calls.map(
    ([sql]) => sql,
  )
  expect(health).toMatch(
    /analytics_procedures_v1.*analytics_versions_v1.*analytics_runs_v1\s+r LIMIT 0/s,
  )
  expect(health).toContain('v.manifest, v.source')
  expect(health).toContain('r.input, r.output, r.error')
  expect(health).toContain(
    'p.active_version_id, p.protected, p.protection_enabled',
  )
  expect(overview).toMatch(/attention_24h.*FROM analytics_runs_v1/s)
  expect(recent).toMatch(
    /ORDER BY COALESCE\(queued_at, started_at\) DESC, id DESC LIMIT 8/,
  )
  expect(database.connect).toHaveBeenCalledExactlyOnceWith({
    connectionString: 'postgresql://db.example.test/wrapeo',
    max: 6,
    connectionTimeoutMillis: 2000,
    query_timeout: 5000,
    statement_timeout: 4000,
    application_name: 'wrapeo_analytics',
  })
  const log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  expect(database.on).toHaveBeenCalledWith('error', expect.any(Function))
  database.on.mock.calls[0][1](new Error('sensitive connection detail'))
  expect(log).toHaveBeenCalledExactlyOnceWith(
    'Analytics lost an idle database connection.',
  )
})

test('paginates procedures and escapes wildcard characters in a bound query', async () => {
  const catalog = await import('./catalog.server')
  const rows = Array.from({ length: 26 }, () => procedure)
  database.query.mockResolvedValue({ rows })
  expect(await catalog.procedures('a%_\\', 2)).toEqual({
    rows: rows.slice(0, 25),
    hasMore: true,
  })
  expect(database.query).toHaveBeenLastCalledWith(
    expect.stringContaining('slug ILIKE $2'),
    ['a%_\\', '%a\\%\\_\\\\%', 26, 25],
  )
  expect(await catalog.procedures('', 1000)).toEqual({
    rows: rows.slice(0, 25),
    hasMore: false,
  })
})

test('requires a matching procedure before reading its version history', async () => {
  const catalog = await import('./catalog.server')
  database.query.mockResolvedValueOnce({ rows: [] })
  expect(await catalog.versions(id, 1)).toBeNull()
  expect(database.query).toHaveBeenCalledTimes(1)
  database.query
    .mockResolvedValueOnce({ rows: [procedure] })
    .mockResolvedValueOnce({ rows: [{ id }] })
  expect(await catalog.versions(id, 3)).toEqual({
    procedure,
    rows: [{ id }],
    hasMore: false,
  })
  expect(database.query).toHaveBeenNthCalledWith(
    2,
    expect.stringContaining('analytics_procedures_v1 p WHERE id = $1'),
    [id],
  )
  expect(database.query).toHaveBeenLastCalledWith(
    expect.stringContaining('ORDER BY created_at DESC, id DESC'),
    [id, 26, 50],
  )
})

test('binds run slug/UUID and UTC dates, and includes payloads only for details', async () => {
  const catalog = await import('./catalog.server')
  database.query
    .mockResolvedValueOnce({ rows: [{ id }] })
    .mockResolvedValue({ rows: [] })
  expect(
    await catalog.runs({
      q: id,
      page: 2,
      status: 'failed',
      from: '2024-02-29',
      to: '2024-03-01',
      version: id,
    }),
  ).toEqual({ rows: [{ id }], hasMore: false })
  const [sql] = database.query.mock.calls[0]
  expect(sql).toContain(
    "COALESCE(queued_at, started_at) >= ($5::date::timestamp AT TIME ZONE 'UTC')",
  )
  expect(sql).toContain(
    "COALESCE(queued_at, started_at) < (($6::date + 1)::timestamp AT TIME ZONE 'UTC')",
  )
  expect(sql).toContain('version_id = $7::uuid')
  expect(sql).not.toContain('input')
  expect(database.query.mock.calls[0][1]).toEqual([
    id,
    `%${id}%`,
    id,
    'failed',
    '2024-02-29',
    '2024-03-01',
    id,
    26,
    25,
  ])
  await catalog.runs({
    q: 'weather',
    page: 1,
    status: '',
    from: '',
    to: '',
    version: '',
  })
  expect(database.query.mock.calls[1][1]).toEqual([
    'weather',
    '%weather%',
    null,
    '',
    null,
    null,
    null,
    26,
    0,
  ])
  expect(await catalog.run(id)).toBeNull()
  expect(await catalog.version(id)).toBeNull()
  database.query
    .mockResolvedValueOnce({ rows: [{ id, input: '{}' }] })
    .mockResolvedValueOnce({ rows: [{ id, source: 'export default {}' }] })
  expect(await catalog.run(id)).toEqual({ id, input: '{}' })
  expect(database.query).toHaveBeenLastCalledWith(
    expect.stringContaining('input, output, error'),
    [id],
  )
  expect(await catalog.version(id)).toEqual({ id, source: 'export default {}' })
  expect(database.query).toHaveBeenLastCalledWith(
    expect.stringContaining('manifest, source'),
    [id],
  )
})

test('returns a generic failure when configuration is missing or a query fails', async () => {
  const catalog = await import('./catalog.server')
  const log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  vi.stubEnv('WRAPEO_ANALYTICS_DATABASE_URL', undefined)
  await expect(catalog.databaseReady()).rejects.toThrow(
    'The Analytics database is unavailable.',
  )
  expect(database.connect).not.toHaveBeenCalled()
  vi.stubEnv(
    'WRAPEO_ANALYTICS_DATABASE_URL',
    'postgresql://db.example.test/wrapeo',
  )
  database.query.mockRejectedValue(new Error('sensitive query detail'))
  await expect(catalog.databaseReady()).rejects.toThrow(
    'The Analytics database is unavailable.',
  )
  expect(log.mock.calls).toEqual([
    ['Analytics database query failed.'],
    ['Analytics database query failed.'],
  ])
})

test('reads the newest three starts and the latest successful payload pair for the selected version only', async () => {
  const catalog = await import('./catalog.server')
  const otherVersion = 'a0000000-0000-0000-0000-000000000002'
  const firstVersion = { id, slug: 'weather' }
  const secondVersion = { id: otherVersion, slug: 'weather' }
  const recent = [{ id: 'newest' }, { id: 'second' }, { id: 'third' }]
  const example = {
    id: 'older-success',
    input: '{"n":9007199254740993}',
    output: '{"n":9007199254740994}',
  }
  database.query
    .mockResolvedValueOnce({ rows: [firstVersion] })
    .mockResolvedValueOnce({ rows: recent })
    .mockResolvedValueOnce({ rows: [example] })
    .mockResolvedValueOnce({ rows: [secondVersion] })
    .mockResolvedValueOnce({ rows: [{ id: 'other-run' }] })
    .mockResolvedValueOnce({ rows: [] })
    .mockResolvedValueOnce({ rows: [] })

  expect(await catalog.inspectVersion(id)).toEqual({
    version: firstVersion,
    recentRuns: recent,
    example,
  })
  expect(await catalog.inspectVersion(otherVersion)).toEqual({
    version: secondVersion,
    recentRuns: [{ id: 'other-run' }],
    example: null,
  })
  expect(await catalog.inspectVersion('missing')).toBeNull()
  for (const [offset, versionId] of [
    [2, id],
    [5, otherVersion],
  ] as const) {
    expect(database.query).toHaveBeenNthCalledWith(
      offset,
      expect.stringContaining(
        'WHERE r.version_id = $1 ORDER BY COALESCE(queued_at, started_at) DESC, id DESC LIMIT 3',
      ),
      [versionId],
    )
    expect(database.query).toHaveBeenNthCalledWith(
      offset + 1,
      expect.stringMatching(
        /SELECT id, input, output.*WHERE version_id = \$1 AND status = 'succeeded'.*ORDER BY started_at DESC, id DESC LIMIT 1/s,
      ),
      [versionId],
    )
  }
  expect(database.query).toHaveBeenCalledTimes(7)
})
