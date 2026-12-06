import { isNotFound, isRedirect, redirect } from '@tanstack/react-router'
import { beforeEach, expect, test, vi } from 'vitest'
import * as catalog from '@/entities/catalog/index.server'
import { requireAdmin } from '@/features/admin-session/index.server'
import * as api from './catalog'

type Validator = (input: unknown) => unknown
type Handler = (ctx: { data: unknown }) => Promise<unknown>
vi.mock('@tanstack/react-start', () => ({
  createServerFn: () => {
    let validate: Validator = (input) => input
    const builder = {
      validator(validator: Validator) {
        validate = validator
        return builder
      },
      handler:
        (handle: Handler) =>
        async ({ data }: { data?: unknown } = {}) =>
          handle({ data: validate(data) }),
    }
    return builder
  },
}))
vi.mock('@/features/admin-session/index.server', () => ({
  requireAdmin: vi.fn(),
}))
vi.mock('@/entities/catalog/index.server', () => ({
  overview: vi.fn(),
  recentRuns: vi.fn(),
  procedures: vi.fn(),
  versions: vi.fn(),
  inspectVersion: vi.fn(),
  runs: vi.fn(),
  run: vi.fn(),
  procedureSlug: vi.fn(),
}))

const id = 'a0000000-0000-0000-0000-000000000001'

beforeEach(() => {
  vi.resetAllMocks()
})

const calls = [
  () => api.loadOverview(),
  () => api.loadActivity(),
  () => api.loadProcedures({ data: {} }),
  () => api.loadVersions({ data: { id, page: 1 } }),
  () => api.loadVersion({ data: id }),
  () => api.loadRuns({ data: {} }),
  () => api.loadRun({ data: id }),
  () => api.loadProcedureGrants({ data: { id, cursor: 'opaque-cursor' } }),
]

test('requires an admin independently for every catalog RPC', async () => {
  vi.mocked(requireAdmin).mockImplementation(() => {
    throw redirect({ to: '/sign-in' })
  })
  for (const call of calls) {
    const result = await call().catch((error) => error)
    expect(isRedirect(result) && result.options.to).toBe('/sign-in')
  }
  expect(requireAdmin).toHaveBeenCalledTimes(calls.length)
  for (const query of Object.values(catalog))
    expect(query).not.toHaveBeenCalled()
})

test('forwards normalized list filters and preserves the requested record ID', async () => {
  vi.mocked(requireAdmin).mockReturnValue('operator')
  const counts = {
    procedures: '1',
    versions: '2',
    queued: '0',
    running: '0',
    runs_24h: '3',
    attention_24h: '1',
  }
  vi.mocked(catalog.overview).mockResolvedValue(counts)
  vi.mocked(catalog.recentRuns).mockResolvedValue([])
  const list = { rows: [], hasMore: false }
  vi.mocked(catalog.procedures).mockResolvedValue(list)
  vi.mocked(catalog.runs).mockResolvedValue(list)
  const versions = {
    procedure: {
      id,
      slug: 'weather',
      active_version_id: null,
      protected: false,
      protection_enabled: false,
    },
    ...list,
  }
  vi.mocked(catalog.versions).mockResolvedValue(versions)
  expect(await api.loadOverview()).toEqual(counts)
  expect(await api.loadActivity()).toEqual([])
  expect(
    await api.loadProcedures({ data: { q: ' weather ', page: '02' } }),
  ).toEqual(list)
  expect(catalog.procedures).toHaveBeenCalledWith('weather', 2)
  expect(
    await api.loadRuns({
      data: { q: 0, status: 'invalid', to: '2024-02-29', page: 1001 },
    }),
  ).toEqual(list)
  expect(catalog.runs).toHaveBeenCalledWith({
    q: '',
    status: '',
    from: '',
    to: '2024-02-29',
    version: '',
    page: 1,
  })
  expect(await api.loadVersions({ data: { id, page: 0 } })).toEqual(versions)
  expect(catalog.versions).toHaveBeenCalledWith(id, 1)
})

test('treats malformed IDs and absent rows as not found', async () => {
  vi.mocked(requireAdmin).mockReturnValue('operator')
  vi.mocked(catalog.versions).mockResolvedValue(null)
  vi.mocked(catalog.inspectVersion).mockResolvedValue(null)
  vi.mocked(catalog.run).mockResolvedValue(null)
  const detail = [
    [
      (value: string) => api.loadVersions({ data: { id: value, page: 1 } }),
      catalog.versions,
    ],
    [
      (value: string) => api.loadVersion({ data: value }),
      catalog.inspectVersion,
    ],
    [(value: string) => api.loadRun({ data: value }), catalog.run],
  ] as const
  for (const [load, query] of detail) {
    expect(isNotFound(await load('invalid').catch((error) => error))).toBe(true)
    expect(query).not.toHaveBeenCalled()
    expect(isNotFound(await load(id).catch((error) => error))).toBe(true)
    expect(query).toHaveBeenCalledTimes(1)
  }
})

test('reads exact-version grants from Core only for entitled signed-in administrators', async () => {
  const versions = {
    procedure: {
      id,
      slug: 'weather',
      active_version_id: id,
      protected: true,
      protection_enabled: false,
    },
    rows: [],
    hasMore: false,
  }
  vi.mocked(catalog.versions).mockResolvedValue(versions)
  vi.mocked(requireAdmin).mockReturnValue('operator')
  const fetchCore = vi.fn<typeof fetch>()
  vi.stubGlobal('fetch', fetchCore)
  vi.stubEnv('WRAPEO_ANALYTICS_TOKEN_ADMINS', 'manager')
  vi.stubEnv('WRAPEO_AGENT_ADMIN_TOKEN', 'fixture-private-management-key')
  vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://core:8080')
  try {
    expect(await api.loadVersions({ data: { id, page: 1 } })).toEqual(versions)
    expect(fetchCore).not.toHaveBeenCalled()

    vi.mocked(requireAdmin).mockReturnValue('manager')
    fetchCore.mockResolvedValueOnce(
      Response.json({
        protected: true,
        protection_enabled: false,
        grants: [
          {
            agent_token_id: id,
            agent_name: 'Runner',
            version_id: id,
            credential: 'private',
          },
        ],
        credential: 'private',
      }),
    )
    fetchCore.mockResolvedValueOnce(
      Response.json({
        version_id: id,
        approved: true,
        slots: [{ name: 'SOME_TOKEN', configured: false, value: 'hidden' }],
        operations: [],
      }),
    )
    expect(await api.loadVersions({ data: { id, page: 1 } })).toEqual({
      ...versions,
      secrets: {
        data: {
          version_id: id,
          approved: true,
          slots: [{ name: 'SOME_TOKEN', configured: false }],
          operations: [],
        },
      },
      access: {
        data: {
          protected: true,
          protectionEnabled: false,
          grants: [{ versionId: id, tokenId: id, agentName: 'Runner' }],
        },
      },
    })
    expect(fetchCore).toHaveBeenNthCalledWith(
      1,
      new URL('http://core:8080/v1/auth/procedures/weather/access'),
      expect.objectContaining({
        method: 'GET',
        redirect: 'error',
        headers: expect.objectContaining({
          Authorization: 'Bearer fixture-private-management-key',
        }),
      }),
    )

    expect(fetchCore).toHaveBeenLastCalledWith(
      new URL(
        `http://core:8080/v1/admin/procedures/weather/secrets?version_id=${id}`,
      ),
      expect.objectContaining({ method: 'GET' }),
    )
    fetchCore.mockResolvedValueOnce(
      Response.json({
        protected: true,
        protection_enabled: false,
        grants: [{ version_id: '../invalid' }],
      }),
    )
    fetchCore.mockResolvedValueOnce(new Response(null, { status: 404 }))
    expect(await api.loadVersions({ data: { id, page: 1 } })).toEqual({
      ...versions,
      secrets: { error: 'missing' },
      access: { error: 'unavailable' },
    })
  } finally {
    vi.unstubAllEnvs()
    vi.unstubAllGlobals()
  }
})

test('checks administrator authority and forwards opaque grant cursors unchanged', async () => {
  vi.mocked(requireAdmin).mockReturnValue('operator')
  const core = vi.fn<typeof fetch>()
  vi.stubGlobal('fetch', core)
  vi.stubEnv('WRAPEO_ANALYTICS_TOKEN_ADMINS', 'manager')
  vi.stubEnv('WRAPEO_AGENT_ADMIN_TOKEN', 'fixture-private-management-key')
  vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://core:8080')
  const cursor = 'opaque+/='
  try {
    expect(await api.loadProcedureGrants({ data: { id, cursor } })).toEqual({
      error: 'forbidden',
    })
    vi.mocked(requireAdmin).mockReturnValue('manager')
    expect(await api.loadProcedureGrants({ data: { id, cursor: '' } })).toEqual(
      { error: 'invalid' },
    )
    expect(catalog.procedureSlug).not.toHaveBeenCalled()
    vi.mocked(catalog.procedureSlug).mockResolvedValue('weather')
    core.mockResolvedValueOnce(
      Response.json({
        protected: true,
        grants: [],
        revision: 3,
        next_cursor: 'next-page',
      }),
    )
    expect(await api.loadProcedureGrants({ data: { id, cursor } })).toEqual({
      data: {
        protected: true,
        grants: [],
        revision: 3,
        nextCursor: 'next-page',
      },
    })
    expect(core).toHaveBeenLastCalledWith(
      new URL(
        'http://core:8080/v1/auth/procedures/weather/access?cursor=opaque%2B%2F%3D',
      ),
      expect.objectContaining({ method: 'GET' }),
    )
  } finally {
    vi.unstubAllEnvs()
    vi.unstubAllGlobals()
  }
})
