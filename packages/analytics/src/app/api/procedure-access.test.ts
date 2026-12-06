import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { procedureSlug } from '@/entities/catalog/index.server'
import { currentUser, sameOrigin } from '@/features/admin-session/index.server'
import {
  deleteProcedure,
  mutateProcedureAccess,
} from './procedure-access.server'

vi.mock('@/entities/catalog/index.server', () => ({ procedureSlug: vi.fn() }))
vi.mock('@/features/admin-session/index.server', () => ({
  currentUser: vi.fn(),
  sameOrigin: vi.fn(),
}))

const procedure = '00000000-0000-0000-0000-000000000001'
const version = '00000000-0000-0000-0000-000000000002'
const token = '00000000-0000-0000-0000-000000000003'
const fetchCore = vi.fn<typeof fetch>()

function request(method: 'PUT' | 'DELETE', body: unknown) {
  return new Request('https://analytics.test/procedures/id', {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('fetch', fetchCore)
  vi.stubEnv('WRAPEO_ANALYTICS_TOKEN_ADMINS', 'manager')
  vi.stubEnv('WRAPEO_AGENT_ADMIN_TOKEN', 'fixture-manager-credential')
  vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://core:8080')
  vi.mocked(currentUser).mockReturnValue('manager')
  vi.mocked(sameOrigin).mockReturnValue(true)
  vi.mocked(procedureSlug).mockResolvedValue('weather')
})
afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

test('blocks mismatched origins, ordinary admins and invalid IDs before Core calls', async () => {
  vi.mocked(sameOrigin).mockReturnValueOnce(false)
  expect(
    (
      await mutateProcedureAccess(
        request('PUT', { protected: true }),
        procedure,
      )
    ).status,
  ).toBe(403)
  vi.mocked(currentUser).mockReturnValueOnce('ordinary')
  expect(
    (
      await mutateProcedureAccess(
        request('DELETE', { versionId: version, tokenId: token }),
        procedure,
      )
    ).status,
  ).toBe(403)
  expect(
    (await mutateProcedureAccess(request('PUT', { protected: true }), 'bad-id'))
      .status,
  ).toBe(404)
  expect(
    (
      await mutateProcedureAccess(
        request('PUT', { versionId: version, tokenId: 'bad-id' }),
        procedure,
      )
    ).status,
  ).toBe(422)
  expect(
    (
      await mutateProcedureAccess(
        request('PUT', { protected: 'x'.repeat(4097) }),
        procedure,
      )
    ).status,
  ).toBe(413)
  expect(procedureSlug).not.toHaveBeenCalled()
  expect(fetchCore).not.toHaveBeenCalled()
})

test('sends only the procedure protection intent or exact version and token UUIDs', async () => {
  fetchCore.mockResolvedValueOnce(
    Response.json({ protected: true, token: 'private' }),
  )
  const updated = await mutateProcedureAccess(
    request('PUT', { protected: true }),
    procedure,
  )
  expect(await updated.json()).toStrictEqual({ protected: true })
  expect(fetchCore).toHaveBeenLastCalledWith(
    new URL('http://core:8080/v1/auth/procedures/weather/access'),
    expect.objectContaining({
      method: 'PUT',
      body: '{"protected":true}',
      headers: expect.objectContaining({
        Authorization: 'Bearer fixture-manager-credential',
      }),
      redirect: 'error',
    }),
  )
  for (const method of ['PUT', 'DELETE'] as const) {
    fetchCore.mockResolvedValueOnce(new Response(null, { status: 204 }))
    expect(
      (
        await mutateProcedureAccess(
          request(method, { versionId: version, tokenId: token }),
          procedure,
        )
      ).status,
    ).toBe(204)
    expect(fetchCore).toHaveBeenLastCalledWith(
      new URL(
        `http://core:8080/v1/auth/procedures/weather/access/${version}/${token}`,
      ),
      expect.objectContaining({ method, body: undefined }),
    )
  }
})

test('sanitizes Core failures and does not send grant requests for a missing procedure', async () => {
  vi.mocked(procedureSlug).mockResolvedValueOnce(null)
  expect(
    (
      await mutateProcedureAccess(
        request('PUT', { versionId: version, tokenId: token }),
        procedure,
      )
    ).status,
  ).toBe(404)
  expect(fetchCore).not.toHaveBeenCalled()
  fetchCore.mockResolvedValueOnce(
    new Response('private failure', { status: 409 }),
  )
  const result = await mutateProcedureAccess(
    request('PUT', { versionId: version, tokenId: token }),
    procedure,
  )
  expect(result.status).toBe(409)
  expect(await result.json()).toEqual({ error: 'conflict' })
})

test('requires a revision before making the procedure public and forwards the reviewed value', async () => {
  expect(
    (
      await mutateProcedureAccess(
        request('PUT', { protected: false }),
        procedure,
      )
    ).status,
  ).toBe(422)
  expect(fetchCore).not.toHaveBeenCalled()
  fetchCore.mockResolvedValueOnce(
    new Response('private failure', { status: 409 }),
  )
  const result = await mutateProcedureAccess(
    request('PUT', { protected: false, expected_revision: 23 }),
    procedure,
  )
  expect(result.status).toBe(409)
  expect(fetchCore).toHaveBeenLastCalledWith(
    new URL('http://core:8080/v1/auth/procedures/weather/access'),
    expect.objectContaining({
      method: 'PUT',
      body: JSON.stringify({ protected: false, expected_revision: 23 }),
    }),
  )
})

test('archives the looked-up procedure with administrator authorization and origin validation', async () => {
  vi.mocked(currentUser).mockReturnValueOnce('ordinary')
  expect((await deleteProcedure(procedure)).status).toBe(403)
  vi.mocked(sameOrigin).mockReturnValueOnce(false)
  expect((await deleteProcedure(procedure)).status).toBe(403)
  expect(fetchCore).not.toHaveBeenCalled()
  fetchCore.mockResolvedValueOnce(new Response(null, { status: 204 }))
  expect((await deleteProcedure(procedure)).status).toBe(204)
  expect(fetchCore).toHaveBeenLastCalledWith(
    new URL('http://core:8080/v1/admin/procedures/weather'),
    expect.objectContaining({
      method: 'DELETE',
      body: undefined,
    }),
  )
})
