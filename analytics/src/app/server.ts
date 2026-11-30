import handler from '@tanstack/react-start/server-entry'

export default {
  async fetch(request: Request): Promise<Response> {
    const response = await handler.fetch(request)
    const headers = new Headers(response.headers)
    headers.set('Cache-Control', 'private, no-store')
    headers.set(
      'Content-Security-Policy',
      "frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
    )
    headers.set('Referrer-Policy', 'same-origin')
    headers.set('X-Content-Type-Options', 'nosniff')
    return new Response(response.body, {
      status: response.status,
      statusText: response.statusText,
      headers,
    })
  },
}
