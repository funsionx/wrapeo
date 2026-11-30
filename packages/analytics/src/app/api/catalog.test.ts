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
    procedure: { id, slug: 'weather', active_version_id: null },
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
