import { beforeEach, expect, test, vi } from 'vitest'
import { databaseReady } from '@/entities/catalog/index.server'
import { configuredAdmins } from '@/features/admin-session/index.server'
import { Route } from './routes/healthz'

vi.mock('@/entities/catalog/index.server', () => ({ databaseReady: vi.fn() }))
vi.mock('@/features/admin-session/index.server', () => ({
  configuredAdmins: vi.fn(),
}))

async function requestHealth() {
  const handlers = Route.options.server?.handlers
  const get = handlers && 'GET' in handlers && handlers.GET
  if (typeof get !== 'function') throw new Error('Missing health endpoint')
  const response = await get({
    request: new Request('http://localhost/healthz'),
    pathname: '/healthz',
    context: undefined,
    params: {},
    next: () => {
      throw new Error('The health endpoint continued without a response')
    },
  })
  if (!(response instanceof Response))
    throw new Error('Missing health response')
  return response
}

beforeEach(() => vi.resetAllMocks())

test('checks both administrative configuration and database readiness', async () => {
  const response = await requestHealth()
  expect(response.status).toBe(200)
  await expect(response.text()).resolves.toBe('ok\n')
  expect(configuredAdmins).toHaveBeenCalledOnce()
  expect(databaseReady).toHaveBeenCalledOnce()
})

test('withholds internal failures from health responses', async () => {
  vi.mocked(configuredAdmins).mockRejectedValueOnce(
    new Error('private admin filename'),
  )
  const unconfigured = await requestHealth()
  expect(unconfigured.status).toBe(503)
  await expect(unconfigured.text()).resolves.toBe('unavailable\n')
  expect(databaseReady).not.toHaveBeenCalled()
  vi.mocked(databaseReady).mockRejectedValueOnce(
    new Error('private database information'),
  )
  const inaccessible = await requestHealth()
  expect(inaccessible.status).toBe(503)
  await expect(inaccessible.text()).resolves.toBe('unavailable\n')
})
