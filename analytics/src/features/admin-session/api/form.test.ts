import { beforeEach, expect, test, vi } from 'vitest'
import { sameOrigin, signIn, signOut } from './auth.server'
import { signInResponse, signOutResponse } from './form.server'

vi.mock('./auth.server', () => ({
  sameOrigin: vi.fn(),
  signIn: vi.fn(),
  signOut: vi.fn(),
}))

const url = 'https://analytics.example.test/sign-in'

function submit(
  body: string,
  contentType = 'application/x-www-form-urlencoded',
) {
  return signInResponse(
    new Request(url, {
      method: 'POST',
      headers: { 'Content-Type': contentType },
      body,
    }),
  )
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(sameOrigin).mockReturnValue(true)
})

test('checks media type and origin before looking at submitted credentials', async () => {
  expect((await submit('{}', 'application/json')).status).toBe(403)
  expect(sameOrigin).not.toHaveBeenCalled()
  vi.mocked(sameOrigin).mockReturnValue(false)
  expect((await submit('username=operator')).status).toBe(403)
  expect(signIn).not.toHaveBeenCalled()
})

test('bounds incoming body bytes and preserves percent-encoded credentials', async () => {
  const tooLarge = await submit('x'.repeat(8193))
  expect(tooLarge.status).toBe(413)
  expect(signIn).not.toHaveBeenCalled()
  vi.mocked(signIn).mockResolvedValue('success')
  const result = await submit(
    'username=admin%40example.test&password=%F0%9F%90%88%2B+',
    'application/x-www-form-urlencoded; charset=UTF-8',
  )
  expect(signIn).toHaveBeenLastCalledWith('admin@example.test', '🐈+ ')
  expect(result.status).toBe(303)
  expect(result.headers.get('Location')).toBe('/')
})

test('maps empty credentials, authentication outcomes, and temporary errors to HTTP responses', async () => {
  const request = new Request(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
  })
  vi.mocked(signIn).mockResolvedValue('invalid')
  expect((await signInResponse(request)).headers.get('Location')).toBe(
    '/sign-in?notice=invalid',
  )
  expect(signIn).toHaveBeenCalledWith('', '')
  vi.mocked(signIn).mockResolvedValue('limited')
  expect((await submit('username=operator')).headers.get('Location')).toBe(
    '/sign-in?notice=limited',
  )
  vi.mocked(signIn).mockResolvedValue('origin')
  expect((await submit('username=operator')).status).toBe(403)
  vi.mocked(signIn).mockRejectedValue(new Error('unavailable'))
  expect((await submit('username=operator')).headers.get('Location')).toBe(
    '/sign-in?notice=unavailable',
  )
})

test('clears client storage only after a permitted sign-out', () => {
  vi.mocked(signOut).mockReturnValue(false)
  expect(signOutResponse().status).toBe(403)
  vi.mocked(signOut).mockReturnValue(true)
  const result = signOutResponse()
  expect(result.status).toBe(303)
  expect(result.headers.get('Location')).toBe('/sign-in')
  expect(result.headers.get('Clear-Site-Data')).toBe('"cache", "storage"')
})
