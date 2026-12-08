import { isNotFound, isRedirect, redirect } from '@tanstack/react-router'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import {
  currentUser,
  requireAdmin,
  sameOrigin,
} from '@/features/admin-session/index.server'
import { loadAgentTokens } from './agent-tokens'
import { mutateAgentTokens } from './agent-tokens.server'

vi.mock('@tanstack/react-start', () => ({
  createServerFn: () => ({
    validator: (validate: (value: string) => string) => ({
      handler:
        (handler: (ctx: { data: string }) => Promise<unknown>) =>
        ({ data }: { data: string }) =>
          Promise.resolve().then(() => handler({ data: validate(data) })),
    }),
  }),
}))
vi.mock('@/features/admin-session/index.server', () => ({
  currentUser: vi.fn(),
  requireAdmin: vi.fn(),
  sameOrigin: vi.fn(),
}))

const fetchCore = vi.fn<typeof fetch>()
const id = 'a0000000-0000-0000-0000-000000000001'
const cursor = 'a0000000-0000-0000-0000-000000000002'
const administrator = 'operator'
const adminSecret = 'fixture-private-agent-admin'
const minted = `wea_${'g'.repeat(42)}A`
const issuance = {
  name: 'Release bot',
  scopes: ['catalog:read', 'runs:execute'],
  ttl_days: 7,
}
const credential = {
  id,
  name: issuance.name,
  scopes: issuance.scopes,
  created_at: '2026-12-02T10:00:00Z',
  expires_at: '2026-12-09T10:00:00Z',
}

function mutationRequest(body: unknown, action: 'issue' | 'revoke' = 'issue') {
  return new Request('https://analytics.test/agent-tokens', {
    method: action === 'issue' ? 'POST' : 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('fetch', fetchCore)
  vi.stubEnv('WRAPEO_ANALYTICS_TOKEN_ADMINS', 'editor, operator')
  vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://core:8080')
  vi.stubEnv('WRAPEO_AGENT_ADMIN_TOKEN', adminSecret)
  vi.mocked(currentUser).mockReturnValue(administrator)
  vi.mocked(requireAdmin).mockReturnValue(administrator)
  vi.mocked(sameOrigin).mockReturnValue(true)
})

afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

test('guards list RPCs independently and never falls back to another credential', async () => {
  vi.mocked(requireAdmin).mockImplementationOnce(() => {
    throw redirect({ to: '/sign-in' })
  })
  expect(
    isRedirect(await loadAgentTokens({ data: '' }).catch((error) => error)),
  ).toBe(true)
  vi.mocked(requireAdmin).mockReturnValueOnce('Operator')
  expect(
    isNotFound(await loadAgentTokens({ data: '' }).catch((error) => error)),
  ).toBe(true)
  vi.stubEnv('WRAPEO_TOKEN', 'installation-token')
  vi.stubEnv('WRAPEO_CANDIDATE_TOKEN', 'candidate-token')
  vi.stubEnv('WRAPEO_AGENT_ADMIN_TOKEN', undefined)
  expect(
    isNotFound(await loadAgentTokens({ data: '' }).catch((error) => error)),
  ).toBe(true)
  expect(fetchCore).not.toHaveBeenCalled()
})

test('binds a UUID cursor and returns only projected metadata from Core', async () => {
  fetchCore.mockResolvedValueOnce(
    Response.json({
      tokens: [{ ...credential, token: minted, hash: 'private-hash' }],
      next_cursor: cursor,
      token: adminSecret,
    }),
  )
  expect(await loadAgentTokens({ data: cursor })).toEqual({
    data: { tokens: [credential], next_cursor: cursor },
  })
  expect(fetchCore).toHaveBeenLastCalledWith(
    new URL(`http://core:8080/v1/auth/agent-tokens?cursor=${cursor}`),
    expect.objectContaining({
      method: 'GET',
      headers: {
        Authorization: `Bearer ${adminSecret}`,
        Accept: 'application/json',
      },
      redirect: 'error',
      signal: expect.any(AbortSignal),
    }),
  )

  fetchCore.mockResolvedValueOnce(Response.json({ tokens: [] }))
  expect(await loadAgentTokens({ data: 'invalid' })).toEqual({
    data: { tokens: [] },
  })
  expect(fetchCore.mock.calls[1][0]).toEqual(
    new URL('http://core:8080/v1/auth/agent-tokens'),
  )
})

test.each(['issue', 'revoke'] as const)(
  'checks the session, exact origin, and configured authority before %s',
  async (action) => {
    const request = () =>
      mutateAgentTokens(mutationRequest(issuance, action), action)
    vi.mocked(currentUser).mockReturnValueOnce(null)
    expect((await request()).status).toBe(403)
    vi.mocked(sameOrigin).mockReturnValueOnce(false)
    expect((await request()).status).toBe(403)
    vi.mocked(currentUser).mockReturnValueOnce('oper')
    expect((await request()).status).toBe(403)
    vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://secret@core:8080')
    expect((await request()).status).toBe(403)
    expect(fetchCore).not.toHaveBeenCalled()
  },
)

test('validates media type, request bounds, UUIDs, scopes, TTL, and Unicode names', async () => {
  const form = new Request('https://analytics.test/agent-tokens', {
    method: 'POST',
    body: 'name=Release',
  })
  expect((await mutateAgentTokens(form, 'issue')).status).toBe(415)
  const badJson = new Request('https://analytics.test/agent-tokens', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: '{',
  })
  expect((await mutateAgentTokens(badJson, 'issue')).status).toBe(422)
  expect(
    (
      await mutateAgentTokens(
        mutationRequest({ name: 'a'.repeat(5000) }),
        'issue',
      )
    ).status,
  ).toBe(413)
  expect(
    (
      await mutateAgentTokens(
        mutationRequest({ id: '../x' }, 'revoke'),
        'revoke',
      )
    ).status,
  ).toBe(422)
  for (const body of [
    null,
    {},
    { ...issuance, scopes: [] },
    { ...issuance, scopes: ['catalog:read', 'catalog:read'] },
    { ...issuance, scopes: ['admin'] },
    { ...issuance, name: 'x\u007fy' },
    { ...issuance, name: '🐈'.repeat(81) },
    { ...issuance, ttl_days: 91 },
    { ...issuance, ttl_days: 0 },
    { ...issuance, ttl_days: '7' },
    { ...issuance, ttl_days: 1.5 },
  ]) {
    expect(
      (await mutateAgentTokens(mutationRequest(body), 'issue')).status,
    ).toBe(422)
  }
  expect(fetchCore).not.toHaveBeenCalled()
})

test('returns a minted token only in a no-store issue response and revokes by UUID', async () => {
  fetchCore.mockResolvedValueOnce(
    Response.json(
      { credential, token: minted, extra: adminSecret },
      { status: 201 },
    ),
  )
  const issued = await mutateAgentTokens(
    mutationRequest({
      ...issuance,
      name: '  Release bot  ',
      admin_token: 'ignored',
    }),
    'issue',
  )
  expect(issued.status).toBe(201)
  expect(issued.headers.get('Cache-Control')).toBe('private, no-store')
  expect(await issued.json()).toStrictEqual({ credential, token: minted })
  expect(fetchCore).toHaveBeenLastCalledWith(
    new URL('http://core:8080/v1/auth/agent-tokens'),
    expect.objectContaining({
      method: 'POST',
      body: JSON.stringify(issuance),
      redirect: 'error',
    }),
  )

  const revoked = { id, revoked_at: '2026-12-02T10:20:00Z' }
  fetchCore.mockResolvedValueOnce(Response.json({ ...revoked, token: minted }))
  const response = await mutateAgentTokens(
    mutationRequest({ id: id.toUpperCase() }, 'revoke'),
    'revoke',
  )
  expect(response.status).toBe(200)
  expect(await response.json()).toStrictEqual(revoked)
  expect(fetchCore).toHaveBeenLastCalledWith(
    new URL(`http://core:8080/v1/auth/agent-tokens/${id}`),
    expect.objectContaining({ method: 'DELETE', body: undefined }),
  )
})

test('sanitizes Core failures and rejects invalid, oversized, or mismatched receipts', async () => {
  for (const [status, responseStatus, error] of [
    [400, 422, 'invalid'],
    [404, 404, 'missing'],
    [429, 429, 'limited'],
    [401, 502, 'unavailable'],
  ] as const) {
    fetchCore.mockResolvedValueOnce(new Response(adminSecret, { status }))
    const response = await mutateAgentTokens(mutationRequest(issuance), 'issue')
    expect(response.status).toBe(responseStatus)
    expect(await response.json()).toStrictEqual({ error })
  }

  fetchCore.mockResolvedValueOnce(
    Response.json({ credential, token: '' }, { status: 201 }),
  )
  expect(
    (await mutateAgentTokens(mutationRequest(issuance), 'issue')).status,
  ).toBe(502)
  fetchCore.mockResolvedValueOnce(
    Response.json({ id: cursor, revoked_at: '2026-12-02T10:20:00Z' }),
  )
  expect(
    (await mutateAgentTokens(mutationRequest({ id }, 'revoke'), 'revoke'))
      .status,
  ).toBe(502)
  for (const result of [
    { tokens: Array.from({ length: 51 }, () => credential) },
    { tokens: [], next_cursor: 'invalid' },
    { tokens: [{ ...credential, expires_at: 'unknown' }] },
    { tokens: [{ ...credential, revoked_at: 'unknown' }] },
    { tokens: [], padding: 'x'.repeat(65536) },
  ]) {
    fetchCore.mockResolvedValueOnce(Response.json(result))
    expect(await loadAgentTokens({ data: '' })).toStrictEqual({
      error: 'unavailable',
    })
  }
  fetchCore.mockRejectedValueOnce(new Error(adminSecret))
  expect(await loadAgentTokens({ data: '' })).toStrictEqual({
    error: 'unavailable',
  })
})

test('archives revoked tokens in one authorized operation and returns only the count', async () => {
  const request = new Request(
    'https://analytics.test/api/revoked-agent-tokens',
    { method: 'DELETE' },
  )
  vi.mocked(sameOrigin).mockReturnValueOnce(false)
  expect((await mutateAgentTokens(request, 'clear-revoked')).status).toBe(403)
  expect(fetchCore).not.toHaveBeenCalled()
  fetchCore.mockResolvedValueOnce(Response.json({ removed: 3, adminSecret }))
  const result = await mutateAgentTokens(request, 'clear-revoked')
  expect(result.status).toBe(200)
  expect(await result.json()).toEqual({ removed: 3 })
  expect(fetchCore).toHaveBeenLastCalledWith(
    new URL('http://core:8080/v1/auth/agent-tokens/revoked'),
    expect.objectContaining({ method: 'DELETE', body: undefined }),
  )
})
