import { isRedirect, redirect } from '@tanstack/react-router'
import { getRequest } from '@tanstack/react-start/server'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { currentUser, requireAdmin } from './auth.server'
import { guest, session } from './session'

vi.mock('@tanstack/react-start', () => ({
  createServerFn: () => ({
    handler: (handle: () => Promise<unknown>) => handle,
  }),
}))
vi.mock('@tanstack/react-start/server', () => ({ getRequest: vi.fn() }))
vi.mock('./auth.server', () => ({
  currentUser: vi.fn(),
  requireAdmin: vi.fn(),
}))

afterEach(() => vi.unstubAllEnvs())

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubEnv('WRAPEO_ANALYTICS_ORIGIN', 'https://analytics.example.test')
  vi.stubEnv('WRAPEO_ANALYTICS_TOKEN_ADMINS', undefined)
  vi.mocked(getRequest).mockReturnValue(
    new Request('https://analytics.example.test/sign-in'),
  )
})

test('exposes the authenticated username to the admin route and preserves the login redirect', async () => {
  vi.mocked(requireAdmin).mockReturnValue('operator')
  await expect(session()).resolves.toEqual({
    username: 'operator',
    canManageAgentTokens: false,
  })
  vi.mocked(requireAdmin).mockImplementation(() => {
    throw redirect({ to: '/sign-in' })
  })
  const result = await session().catch((error) => error)
  expect(isRedirect(result) && result.options.to).toBe('/sign-in')
})

test('keeps the sign-in screen available to guests and redirects active sessions', async () => {
  vi.mocked(currentUser).mockReturnValue(null)
  await expect(guest()).resolves.toBeUndefined()
  vi.mocked(currentUser).mockReturnValue('operator')
  const result = await guest().catch((error) => error)
  expect(isRedirect(result) && result.options.to).toBe('/')
})

test('redirects only local aliases on the configured port before showing the sign-in form', async () => {
  const origin = 'http://127.0.0.1:3000'
  vi.stubEnv('WRAPEO_ANALYTICS_ORIGIN', origin)
  vi.mocked(getRequest).mockReturnValue(
    new Request('http://localhost:3000/sign-in?notice=invalid'),
  )
  const result = await guest().catch((error) => error)
  expect(isRedirect(result) && result.headers.get('Location')).toBe(
    `${origin}/sign-in`,
  )
  expect(currentUser).not.toHaveBeenCalled()

  for (const address of [
    origin,
    'http://localhost:3001',
    'http://other.example.test:3000',
  ]) {
    vi.mocked(getRequest).mockReturnValue(new Request(`${address}/sign-in`))
    await expect(guest()).resolves.toBeUndefined()
  }
})

test('exposes only the token entitlement flag for matching signed-in users', async () => {
  vi.mocked(requireAdmin).mockReturnValue('operator')
  vi.stubEnv('WRAPEO_ANALYTICS_TOKEN_ADMINS', 'editor, operator')
  vi.stubEnv('WRAPEO_ANALYTICS_CORE_URL', 'http://core:8080')
  vi.stubEnv('WRAPEO_AGENT_ADMIN_TOKEN', 'private-administration-credential')
  await expect(session()).resolves.toEqual({
    username: 'operator',
    canManageAgentTokens: true,
  })
  vi.mocked(requireAdmin).mockReturnValue('Operator')
  await expect(session()).resolves.toEqual({
    username: 'Operator',
    canManageAgentTokens: false,
  })
})
