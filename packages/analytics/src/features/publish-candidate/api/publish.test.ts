import { afterEach, expect, test, vi } from 'vitest'
import { publicationErrorText } from '../model/publication'
import { submitCandidate } from './publish'

const parent = '10000000-0000-0000-0000-000000000001'
const id = '10000000-0000-0000-0000-000000000002'

afterEach(() => vi.unstubAllGlobals())

test('sends only the draft with same-origin browser credentials', async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(Response.json({ version_id: id }, { status: 201 }))
  vi.stubGlobal('fetch', fetch)
  expect(await submitCandidate(parent, 'draft\r\n')).toEqual({ id })
  expect(fetch).toHaveBeenCalledExactlyOnceWith(`/versions/${parent}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'text/plain;charset=UTF-8' },
    body: 'draft\r\n',
    redirect: 'error',
  })
})

test('rejects oversize drafts and shows only known publication messages', async () => {
  const fetch = vi.fn()
  vi.stubGlobal('fetch', fetch)
  expect(await submitCandidate(parent, '🐈'.repeat(262145))).toEqual({
    error: publicationErrorText.too_large,
  })
  expect(fetch).not.toHaveBeenCalled()
  fetch.mockResolvedValueOnce(
    Response.json({ error: 'invalid_source' }, { status: 422 }),
  )
  expect(await submitCandidate(parent, 'draft')).toEqual({
    error: publicationErrorText.invalid_source,
  })
  fetch.mockResolvedValueOnce(
    Response.json({ error: 'unexpected credentials' }, { status: 500 }),
  )
  expect(await submitCandidate(parent, 'draft')).toEqual({
    error: publicationErrorText.unavailable,
  })
  fetch.mockResolvedValueOnce(Response.json({ version_id: '/external' }))
  expect(await submitCandidate(parent, 'draft')).toEqual({
    error: publicationErrorText.unavailable,
  })
  fetch.mockRejectedValueOnce(new Error('network failed'))
  expect(await submitCandidate(parent, 'draft')).toEqual({
    error: publicationErrorText.unavailable,
  })
})
