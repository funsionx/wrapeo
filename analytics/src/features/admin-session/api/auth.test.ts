import { afterEach, beforeEach, expect, test, vi } from 'vitest'

const server = vi.hoisted(() => ({
  getCookie: vi.fn(),
  getRequest: vi.fn(),
  setCookie: vi.fn(),
  readAdmins: vi.fn(),
  verifyPassword: vi.fn(),
}))

vi.mock('@tanstack/react-start/server', () => server)
vi.mock('./config.server.mjs', async (original) => ({
  ...(await original<typeof import('./config.server.mjs')>()),
  readAdmins: server.readAdmins,
}))
vi.mock('./password.server.mjs', async (original) => ({
  ...(await original<typeof import('./password.server.mjs')>()),
  verifyPassword: server.verifyPassword,
}))

const origin = 'https://analytics.example.test'

function requestOrigin(value: string | null) {
  server.getRequest.mockReturnValue(
    new Request(origin, { headers: value ? { Origin: value } : {} }),
  )
}

beforeEach(() => {
  vi.resetModules()
  vi.resetAllMocks()
  vi.stubEnv('WRAPEO_ANALYTICS_ORIGIN', origin)
  vi.setSystemTime(new Date('2026-01-10T12:00:00Z'))
  requestOrigin(origin)
  server.readAdmins.mockResolvedValue(
    new Map([['operator', 'stored-verifier']]),
  )
  server.verifyPassword.mockResolvedValue(true)
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllEnvs()
})

test('issues an eight-hour HTTPS session, rotates its token, and expires it', async () => {
  const auth = await import('./auth.server')
  expect(() => auth.requireAdmin()).toThrow(
    expect.objectContaining({
      options: expect.objectContaining({ to: '/sign-in' }),
    }),
  )
  expect(await auth.signIn('operator', 'password')).toBe('success')
  expect(server.verifyPassword).toHaveBeenCalledWith(
    'password',
    'stored-verifier',
  )
  const token = server.setCookie.mock.calls[0][1]
  expect(server.setCookie).toHaveBeenCalledWith(
    '__Host-wrapeo_analytics',
    expect.stringMatching(/^[A-Za-z0-9_-]{43}$/),
    {
      secure: true,
      httpOnly: true,
      sameSite: 'strict',
      path: '/',
      maxAge: 28800,
    },
  )
  server.getCookie.mockReturnValue(token)
  expect(auth.requireAdmin()).toBe('operator')
  expect(await auth.signIn('operator', 'password')).toBe('success')
  expect(auth.currentUser()).toBeNull()
  server.getCookie.mockReturnValue(server.setCookie.mock.calls[1][1])
  expect(auth.currentUser()).toBe('operator')
  vi.setSystemTime(new Date('2026-01-10T20:00:00Z'))
  expect(auth.currentUser()).toBeNull()
})

test('enforces exact Origin and removes a loopback session on sign-out', async () => {
  vi.stubEnv('WRAPEO_ANALYTICS_ORIGIN', 'http://127.0.0.1:3000')
  const auth = await import('./auth.server')
  requestOrigin('https://other.example.test')
  expect(await auth.signIn('operator', 'password')).toBe('origin')
  expect(auth.signOut()).toBe(false)
  requestOrigin(null)
  expect(auth.sameOrigin()).toBe(false)
  expect(server.setCookie).not.toHaveBeenCalled()
  requestOrigin('http://127.0.0.1:3000')
  expect(await auth.signIn('operator', 'password')).toBe('success')
  server.getCookie.mockReturnValue(server.setCookie.mock.calls[0][1])
  expect(auth.currentUser()).toBe('operator')
  expect(auth.signOut()).toBe(true)
  expect(server.setCookie).toHaveBeenLastCalledWith(
    'wrapeo_analytics_local',
    '',
    {
      secure: false,
      httpOnly: true,
      sameSite: 'strict',
      path: '/',
      maxAge: 0,
    },
  )
  expect(auth.currentUser()).toBeNull()
  server.getCookie.mockReturnValue('malformed')
  expect(auth.currentUser()).toBeNull()
})

test('validates credentials before spending an attempt and resets the per-account window', async () => {
  const auth = await import('./auth.server')
  expect(await auth.signIn('bad name', 'password')).toBe('invalid')
  expect(await auth.signIn('operator', '')).toBe('invalid')
  expect(await auth.signIn('operator', '🐈'.repeat(129))).toBe('invalid')
  expect(server.verifyPassword).not.toHaveBeenCalled()
  server.verifyPassword.mockResolvedValue(false)
  for (let index = 0; index < 6; index += 1) {
    expect(await auth.signIn('unknown-user', 'bad-password')).toBe('invalid')
  }
  expect(server.verifyPassword).toHaveBeenCalledTimes(6)
  expect(server.verifyPassword).toHaveBeenLastCalledWith(
    'bad-password',
    undefined,
  )
  expect(await auth.signIn('unknown-user', 'bad-password')).toBe('limited')
  vi.setSystemTime(new Date('2026-01-10T12:01:00Z'))
  expect(await auth.signIn('unknown-user', 'bad-password')).toBe('invalid')
})

test('limits concurrent checks and releases capacity when verification throws', async () => {
  const auth = await import('./auth.server')
  let rejectCheck: (error: Error) => void = () => {}
  const pending = new Promise<boolean>((_, reject) => {
    rejectCheck = reject
  })
  server.verifyPassword.mockReturnValue(pending)
  const first = auth.signIn('operator', 'password')
  const second = auth.signIn('operator', 'password')
  expect(await auth.signIn('operator', 'password')).toBe('limited')
  rejectCheck(new Error('verification failed'))
  await expect(first).rejects.toThrow('verification failed')
  await expect(second).rejects.toThrow('verification failed')
  server.verifyPassword.mockResolvedValue(true)
  expect(await auth.signIn('operator', 'password')).toBe('success')
})

test('keeps one configuration read in flight and retries after a failure', async () => {
  const auth = await import('./auth.server')
  server.readAdmins.mockRejectedValueOnce(new Error('temporarily missing'))
  const first = auth.configuredAdmins()
  expect(auth.configuredAdmins()).toBe(first)
  await expect(first).rejects.toThrow('temporarily missing')
  await expect(auth.configuredAdmins()).resolves.toEqual(
    new Map([['operator', 'stored-verifier']]),
  )
  expect(server.readAdmins).toHaveBeenCalledTimes(2)
})
