import { isRedirect, redirect } from '@tanstack/react-router'
import { beforeEach, expect, test, vi } from 'vitest'
import { currentUser, requireAdmin } from './auth.server'
import { guest, session } from './session'

vi.mock('@tanstack/react-start', () => ({
  createServerFn: () => ({
    handler: (handle: () => Promise<unknown>) => handle,
  }),
}))
vi.mock('./auth.server', () => ({
  currentUser: vi.fn(),
  requireAdmin: vi.fn(),
}))

beforeEach(() => {
  vi.resetAllMocks()
})

test('exposes the authenticated username to the admin route and preserves the login redirect', async () => {
  vi.mocked(requireAdmin).mockReturnValue('operator')
  await expect(session()).resolves.toEqual({ username: 'operator' })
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
