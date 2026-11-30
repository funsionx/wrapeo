import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { versionSlug } from '@/entities/catalog/index.server'
import { currentUser, sameOrigin } from '@/features/admin-session/index.server'
import { publishCandidate } from './publish-candidate.server'

vi.mock('@/entities/catalog/index.server', () => ({ versionSlug: vi.fn() }))
vi.mock('@/features/admin-session/index.server', () => ({
  currentUser: vi.fn(),
  sameOrigin: vi.fn(),
}))

const parent = 'a0000000-0000-0000-0000-000000000001'
const candidate = {
  version_id: 'a0000000-0000-0000-0000-000000000002',
  content_digest: 'f'.repeat(64),
}
const fetchCore = vi.fn<typeof fetch>()

function request(body: BodyInit, contentType = 'text/plain;charset=UTF-8') {
  return new Request(`https://analytics.test/versions/${parent}`, {
    method: 'POST',
    headers: { 'Content-Type': contentType },
    body,
  })
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('fetch', fetchCore)
  vi.stubEnv('WRAPEO_CANDIDATE_TOKEN', 'candidate-fixture-token')
  vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://core:8080')
  vi.stubEnv('WRAPEO_ANALYTICS_PUBLISHERS', ' editor , second')
  vi.mocked(currentUser).mockReturnValue('editor')
  vi.mocked(sameOrigin).mockReturnValue(true)
  vi.mocked(versionSlug).mockResolvedValue('weather-outlook')
})

afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

test('blocks anonymous sessions, wrong origins and exact-allowlist misses before looking up the parent', async () => {
  vi.mocked(currentUser).mockReturnValueOnce(null)
  expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  vi.mocked(sameOrigin).mockReturnValueOnce(false)
  expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  vi.mocked(currentUser).mockReturnValueOnce('Editor')
  expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  vi.mocked(currentUser).mockReturnValueOnce('edit')
  expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  vi.stubEnv('WRAPEO_ANALYTICS_PUBLISHERS', undefined)
  expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  expect(versionSlug).not.toHaveBeenCalled()
  expect(fetchCore).not.toHaveBeenCalled()
})

test('defaults to read-only when the candidate token or Core origin is missing or malformed', async () => {
  vi.stubEnv('WRAPEO_TOKEN', 'do-not-use-installation-token')
  vi.stubEnv('WRAPEO_CANDIDATE_TOKEN', undefined)
  expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  vi.stubEnv('WRAPEO_CANDIDATE_TOKEN', 'token with spaces')
  expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  vi.stubEnv('WRAPEO_CANDIDATE_TOKEN', 'candidate-fixture-token')
  for (const address of [
    undefined,
    'not a URL',
    'file:///tmp/x',
    'http://name:secret@core:8080',
    'http://core:8080/api?key=value',
    'http://core:8080/#token',
    'http://core:8080/api',
  ]) {
    vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', address)
    expect((await publishCandidate(request('code'), parent)).status).toBe(403)
  }
  expect(fetchCore).not.toHaveBeenCalled()
})

test('rejects invalid IDs, request types, UTF-8, NUL, empty and oversized source', async () => {
  expect((await publishCandidate(request('code'), 'invalid')).status).toBe(404)
  expect(
    (await publishCandidate(request('{}', 'application/json'), parent)).status,
  ).toBe(422)
  expect(
    (await publishCandidate(request(new Uint8Array([0xff])), parent)).status,
  ).toBe(422)
  expect((await publishCandidate(request('a\0b'), parent)).status).toBe(422)
  expect((await publishCandidate(request(''), parent)).status).toBe(422)
  expect(
    (await publishCandidate(request('🐈'.repeat(262145)), parent)).status,
  ).toBe(413)
  expect(versionSlug).not.toHaveBeenCalled()
  expect(fetchCore).not.toHaveBeenCalled()
})

test('relays only source to the scoped Core endpoint and returns a sanitized candidate receipt', async () => {
  const source = '\uFEFFexport const value = "🐈"\r\n'
  fetchCore.mockResolvedValueOnce(
    Response.json(
      { ...candidate, token: 'private Core value' },
      { status: 201 },
    ),
  )
  const response = await publishCandidate(request(source), parent)
  expect(response.status).toBe(201)
  expect(await response.json()).toStrictEqual(candidate)
  expect(versionSlug).toHaveBeenCalledExactlyOnceWith(parent)
  expect(fetchCore).toHaveBeenCalledExactlyOnceWith(
    new URL(
      `http://core:8080/v1/procedures/weather-outlook/versions/${parent}/candidate`,
    ),
    expect.objectContaining({
      method: 'POST',
      headers: {
        Authorization: 'Bearer candidate-fixture-token',
        'Content-Type': 'application/json',
        Accept: 'application/json',
      },
      body: JSON.stringify({ source }),
      redirect: 'error',
      signal: expect.any(AbortSignal),
    }),
  )
  fetchCore.mockResolvedValueOnce(Response.json(candidate, { status: 200 }))
  expect((await publishCandidate(request(source), parent)).status).toBe(201)
})

test('sanitizes lookup errors and every Core failure without following redirects', async () => {
  vi.mocked(versionSlug).mockResolvedValueOnce(null)
  expect((await publishCandidate(request('code'), parent)).status).toBe(404)
  vi.mocked(versionSlug).mockRejectedValueOnce(
    new Error('private database information'),
  )
  expect((await publishCandidate(request('code'), parent)).status).toBe(502)
  expect(fetchCore).not.toHaveBeenCalled()
  for (const [status, responseStatus, error] of [
    [400, 422, 'invalid_source'],
    [422, 422, 'invalid_source'],
    [404, 404, 'missing_parent'],
    [409, 409, 'conflict'],
    [401, 502, 'unavailable'],
    [500, 502, 'unavailable'],
  ] as const) {
    fetchCore.mockResolvedValueOnce(
      new Response('Never expose upstream details', { status }),
    )
    const response = await publishCandidate(request('code'), parent)
    expect(response.status).toBe(responseStatus)
    expect(await response.json()).toEqual({ error })
  }
  fetchCore.mockRejectedValueOnce(new Error('redirect disallowed'))
  expect(
    await (await publishCandidate(request('code'), parent)).json(),
  ).toEqual({ error: 'unavailable' })
  for (const text of [
    'not-json',
    JSON.stringify({ ...candidate, ignored: 'x'.repeat(4096) }),
    JSON.stringify({ ...candidate, content_digest: '/invalid' }),
    JSON.stringify({ ...candidate, content_digest: null }),
    JSON.stringify({ ...candidate, version_id: 'invalid' }),
    JSON.stringify({ ...candidate, version_id: parent }),
  ]) {
    fetchCore.mockResolvedValueOnce(new Response(text, { status: 201 }))
    expect(
      await (await publishCandidate(request('code'), parent)).json(),
    ).toEqual({ error: 'unavailable' })
  }
})
