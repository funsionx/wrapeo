import { getCookie, setCookie } from '@tanstack/react-start/server'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { currentUser, sameOrigin } from '@/features/admin-session/index.server'
import {
  manageSecretAdministration,
  mutateSecretSetup,
  readSecretSetup,
} from './procedure-secrets.server'

vi.mock('@tanstack/react-start/server', () => ({
  getCookie: vi.fn(),
  setCookie: vi.fn(),
}))
vi.mock('@/features/admin-session/index.server', () => ({
  currentUser: vi.fn(),
  sameOrigin: vi.fn(),
  publicOrigin: () => new URL('https://analytics.test'),
}))

const core = vi.fn<typeof fetch>()
const version = '10000000-0000-0000-0000-000000000001'
const invitation = `wei_${'x'.repeat(42)}A`
const session = `wes_${'a'.repeat(42)}A`
const expires = '2099-12-01T12:00:00Z'
const canary = 'canary+=&secret'
const manifest = {
  version_id: version,
  approved: true,
  slots: [{ name: 'SOME_TOKEN', configured: true, value: canary }],
  operations: [
    {
      name: 'activity',
      secret: '$SOME_TOKEN',
      url: 'https://api.example.test/activity',
      query: ['limit'],
      fields: ['count'],
    },
  ],
}

function form(fields: Record<string, string>) {
  return new Request('https://analytics.test/procedure-secrets', {
    method: 'POST',
    body: new URLSearchParams(fields),
  })
}

function admin(body: unknown) {
  return new Request('https://analytics.test/api/secret-administration', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('fetch', core)
  vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://core.test')
  vi.stubEnv('WRAPEO_ANALYTICS_TOKEN_ADMINS', 'manager')
  vi.stubEnv('WRAPEO_AGENT_ADMIN_TOKEN', 'admin-core-token')
  vi.mocked(sameOrigin).mockReturnValue(true)
  vi.mocked(currentUser).mockReturnValue('manager')
})
afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

test('exchanges the invitation only by same-origin POST and keeps the limited bearer in a distinct HttpOnly cookie', async () => {
  vi.mocked(sameOrigin).mockReturnValueOnce(false)
  expect(
    (await mutateSecretSetup(form({ intent: 'accept', invitation }))).status,
  ).toBe(403)
  expect(core).not.toHaveBeenCalled()
  core.mockResolvedValue(
    Response.json(
      { session, expires_at: expires, unexpected: canary },
      { status: 201 },
    ),
  )
  const result = await mutateSecretSetup(
    form({ intent: 'accept', invitation, slug: 'activity' }),
  )
  expect(result.status).toBe(303)
  expect(result.headers.get('Location')).toBe(
    '/procedure-secrets?slug=activity',
  )
  expect(await result.text()).toBe('')
  expect(core).toHaveBeenLastCalledWith(
    new URL('http://core.test/v1/secret-sessions'),
    expect.objectContaining({
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ invitation }),
    }),
  )
  expect(setCookie).toHaveBeenLastCalledWith(
    '__Host-wrapeo_procedure_secrets',
    session,
    expect.objectContaining({
      httpOnly: true,
      secure: true,
      path: '/',
      sameSite: 'strict',
    }),
  )
})

test('reads and updates only the selected procedure using the limited bearer and never echoes a credential value', async () => {
  expect(await readSecretSetup('activity')).toEqual({ needsInvitation: true })
  expect(core).not.toHaveBeenCalled()
  vi.mocked(getCookie).mockReturnValue(session)
  core.mockResolvedValueOnce(Response.json(manifest))
  const result = await readSecretSetup('activity')
  expect(result).toMatchObject({
    data: { slots: [{ name: 'SOME_TOKEN', configured: true }] },
  })
  expect(JSON.stringify(result)).not.toContain(canary)
  expect(core).toHaveBeenLastCalledWith(
    new URL('http://core.test/v1/secret-sessions/procedures/activity'),
    expect.objectContaining({
      headers: {
        Accept: 'application/json',
        Authorization: `Bearer ${session}`,
      },
    }),
  )
  core.mockResolvedValueOnce(new Response(null, { status: 204 }))
  const saved = await mutateSecretSetup(
    form({
      intent: 'save',
      name: 'SOME_TOKEN',
      slug: 'activity',
      value: canary,
      version_id: version,
    }),
  )
  expect(saved.headers.get('Location')).toBe(
    '/procedure-secrets?slug=activity&notice=saved',
  )
  expect(await saved.text()).toBe('')
  const expected = new URL(
    `http://core.test/v1/secret-sessions/procedures/activity/secrets/SOME_TOKEN?version_id=${version}`,
  )
  expect(core).toHaveBeenLastCalledWith(
    expected,
    expect.objectContaining({
      method: 'PUT',
      body: JSON.stringify({ value: canary }),
    }),
  )
  core.mockResolvedValueOnce(new Response(null, { status: 204 }))
  expect(
    (
      await mutateSecretSetup(
        form({
          intent: 'remove',
          name: 'SOME_TOKEN',
          slug: 'activity',
          version_id: version,
        }),
      )
    ).headers.get('Location'),
  ).toContain('notice=removed')
  expect(core).toHaveBeenLastCalledWith(
    expected,
    expect.objectContaining({ method: 'DELETE', body: undefined }),
  )
})

test('requires a token administrator and exact version for approval, and returns a single-use invitation without the Core bearer', async () => {
  vi.mocked(currentUser).mockReturnValueOnce('operator')
  expect(
    (
      await manageSecretAdministration(
        admin({ intent: 'invite', agent_token_id: version }),
      )
    ).status,
  ).toBe(403)
  expect(core).not.toHaveBeenCalled()
  core.mockResolvedValueOnce(
    Response.json(
      { invitation, expires_at: expires, session },
      { status: 201 },
    ),
  )
  const issued = await manageSecretAdministration(
    admin({ intent: 'invite', agent_token_id: version }),
  )
  expect(issued.status).toBe(201)
  expect(await issued.json()).toEqual({ invitation, expires_at: expires })
  core.mockResolvedValueOnce(new Response(null, { status: 204 }))
  const approved = await manageSecretAdministration(
    admin({ intent: 'approve', slug: 'activity', version_id: version }),
  )
  expect(approved.status).toBe(204)
  expect(core).toHaveBeenLastCalledWith(
    new URL('http://core.test/v1/admin/procedures/activity/secrets/approve'),
    expect.objectContaining({
      headers: {
        Accept: 'application/json',
        Authorization: 'Bearer admin-core-token',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ version_id: version }),
    }),
  )
})

test('rejects submissions without the reviewed version and keeps a stale-version failure free of secret values', async () => {
  vi.mocked(getCookie).mockReturnValue(session)
  const input = {
    intent: 'save',
    name: '_API_KEY',
    slug: 'activity',
    value: canary,
  }
  expect(
    (await mutateSecretSetup(form(input))).headers.get('Location'),
  ).toContain('notice=invalid')
  expect(core).not.toHaveBeenCalled()
  core.mockResolvedValueOnce(Response.json({ error: canary }, { status: 409 }))
  const stale = await mutateSecretSetup(form({ ...input, version_id: version }))
  expect(stale.headers.get('Location')).toBe(
    '/procedure-secrets?slug=activity&notice=conflict',
  )
  expect(await stale.text()).toBe('')
})

test('reads, saves and removes credentials for an explicitly selected version before activation', async () => {
  vi.mocked(getCookie).mockReturnValue(session)
  expect(await readSecretSetup('activity', 'not-a-uuid')).toEqual({
    invalidVersion: true,
  })
  expect(core).not.toHaveBeenCalled()

  core.mockResolvedValueOnce(Response.json(manifest))
  expect(await readSecretSetup('activity', version)).toMatchObject({
    data: { version_id: version },
  })
  expect(core).toHaveBeenLastCalledWith(
    new URL(
      `http://core.test/v1/secret-sessions/procedures/activity?version_id=${version}`,
    ),
    expect.objectContaining({ method: 'GET' }),
  )

  const slot = {
    slug: 'activity',
    name: 'SOME_TOKEN',
    version_id: version,
    version,
  }
  const target = new URL(
    `http://core.test/v1/secret-sessions/procedures/activity/secrets/SOME_TOKEN?version_id=${version}&allow_inactive=true`,
  )
  for (const [intent, method, notice] of [
    ['save', 'PUT', 'saved'],
    ['remove', 'DELETE', 'removed'],
  ]) {
    core.mockResolvedValueOnce(new Response(null, { status: 204 }))
    const result = await mutateSecretSetup(
      form({ ...slot, intent, value: canary }),
    )
    expect(result.headers.get('Location')).toBe(
      `/procedure-secrets?slug=activity&version=${version}&notice=${notice}`,
    )
    expect(core).toHaveBeenLastCalledWith(
      target,
      expect.objectContaining({ method }),
    )
  }

  const other = '20000000-0000-0000-0000-000000000001'
  const mismatch = await mutateSecretSetup(
    form({ ...slot, version: other, intent: 'save', value: canary }),
  )
  expect(mismatch.headers.get('Location')).toContain('notice=invalid-version')
  expect(core).toHaveBeenCalledTimes(3)
})

test('checks targeted invitations against the exact grant and keeps the resolved version in the receipt', async () => {
  const request = {
    intent: 'invite',
    agent_token_id: version,
    procedure_slug: 'github-profile',
  }
  expect(
    (
      await manageSecretAdministration(
        admin({ ...request, procedure_slug: '../bad' }),
      )
    ).status,
  ).toBe(422)
  expect(
    (
      await manageSecretAdministration(
        admin({
          intent: 'invite',
          agent_token_id: version,
          version_id: version,
        }),
      )
    ).status,
  ).toBe(422)
  expect(core).not.toHaveBeenCalled()

  core.mockResolvedValueOnce(
    Response.json({ error: 'private Core details' }, { status: 403 }),
  )
  const denied = await manageSecretAdministration(
    admin({ ...request, version_id: version }),
  )
  expect(denied.status).toBe(403)
  expect(await denied.json()).toEqual({ error: 'grant-required' })
  expect(core).toHaveBeenLastCalledWith(
    new URL('http://core.test/v1/admin/secret-invitations'),
    expect.objectContaining({
      method: 'POST',
      body: JSON.stringify({
        agent_token_id: version,
        procedure_slug: 'github-profile',
        version_id: version,
      }),
    }),
  )

  core.mockResolvedValueOnce(
    Response.json({ error: 'private Core details' }, { status: 404 }),
  )
  const missing = await manageSecretAdministration(admin(request))
  expect(missing.status).toBe(404)
  expect(await missing.json()).toEqual({ error: 'procedure-unavailable' })
  expect(core).toHaveBeenLastCalledWith(
    new URL('http://core.test/v1/admin/secret-invitations'),
    expect.objectContaining({
      body: JSON.stringify({
        agent_token_id: version,
        procedure_slug: 'github-profile',
      }),
    }),
  )

  core.mockResolvedValueOnce(
    Response.json(
      { invitation, expires_at: expires, version_id: version, session },
      { status: 201 },
    ),
  )
  const issued = await manageSecretAdministration(admin(request))
  expect(issued.status).toBe(201)
  expect(await issued.json()).toEqual({
    invitation,
    expires_at: expires,
    version_id: version,
  })
})
