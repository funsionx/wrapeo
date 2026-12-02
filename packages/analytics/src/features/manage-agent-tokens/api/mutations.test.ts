import { afterEach, expect, test, vi } from 'vitest'
import { createToken, revokeToken } from './mutations'

const id = '00000000-0000-0000-0000-000000000001'
const issuance = {
  name: 'Release',
  scopes: ['catalog:read' as const],
  ttl_days: 7,
}

afterEach(() => vi.unstubAllGlobals())

test('uses only same-origin JSON mutations and returns a one-time receipt', async () => {
  const credential = {
    id,
    ...issuance,
    created_at: '2026-12-02T10:00:00Z',
    expires_at: '2026-12-09T10:00:00Z',
  }
  const token = `wea_${'x'.repeat(42)}A`
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ credential, token }, { status: 201 }),
    )
  vi.stubGlobal('fetch', fetch)
  expect(await createToken(issuance)).toMatchObject({
    data: { credential: { id }, token },
  })
  expect(fetch).toHaveBeenLastCalledWith('/agent-tokens', {
    body: JSON.stringify(issuance),
    cache: 'no-store',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    method: 'POST',
    redirect: 'error',
  })
  const revoked = { id, revoked_at: '2026-12-02T10:05:00Z' }
  fetch.mockResolvedValueOnce(Response.json(revoked))
  expect(await revokeToken(id)).toStrictEqual({ data: revoked })
  expect(fetch).toHaveBeenLastCalledWith(
    '/agent-tokens',
    expect.objectContaining({ method: 'DELETE', body: JSON.stringify({ id }) }),
  )
})

test('never renders raw mutation errors', async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ error: 'forbidden' }, { status: 403 }),
    )
    .mockResolvedValueOnce(
      Response.json({ error: 'private Core details' }, { status: 502 }),
    )
    .mockResolvedValueOnce(Response.json({ arbitrary: 'invalid receipt' }))
    .mockRejectedValueOnce(new Error('private network detail'))
  vi.stubGlobal('fetch', fetch)
  expect(await createToken(issuance)).toEqual({
    error: 'Your Analytics session cannot manage agent tokens.',
  })
  const safe = {
    error:
      'Could not confirm the change with Core. Check the token list before trying again.',
  }
  expect(await createToken(issuance)).toEqual(safe)
  expect(await revokeToken(id)).toEqual(safe)
  expect(await revokeToken(id)).toEqual(safe)
})
