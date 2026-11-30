import handler from '@tanstack/react-start/server-entry'
import { expect, test, vi } from 'vitest'
import server from './server'

vi.mock('@tanstack/react-start/server-entry', () => ({
  default: { fetch: vi.fn() },
}))

test('adds security headers while forwarding the original streaming body and status', async () => {
  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(new TextEncoder().encode('first '))
      controller.enqueue(new TextEncoder().encode('second'))
      controller.close()
    },
  })
  const original = new Response(stream, {
    status: 202,
    statusText: 'Working',
    headers: { 'Set-Cookie': 'a=b; Path=/' },
  })
  vi.mocked(handler.fetch).mockResolvedValue(original)
  const request = new Request('https://analytics.example.test/')
  const wrapped = await server.fetch(request)
  expect(handler.fetch).toHaveBeenCalledExactlyOnceWith(request)
  expect(wrapped.body).toBe(original.body)
  expect(wrapped.status).toBe(202)
  expect(wrapped.statusText).toBe('Working')
  expect(wrapped.headers.get('Set-Cookie')).toBe('a=b; Path=/')
  expect(wrapped.headers.get('Cache-Control')).toBe('private, no-store')
  expect(wrapped.headers.get('Content-Security-Policy')).toBe(
    "frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
  )
  expect(wrapped.headers.get('Referrer-Policy')).toBe('same-origin')
  expect(wrapped.headers.get('X-Content-Type-Options')).toBe('nosniff')
  await expect(wrapped.text()).resolves.toBe('first second')
})
