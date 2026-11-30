import { sameOrigin, signIn, signOut } from './auth.server'

export async function signInResponse(request: Request) {
  const location = (path: string) =>
    new Response(null, { status: 303, headers: { Location: path } })
  const forbidden = () => new Response('Forbidden\n', { status: 403 })
  if (
    request.headers.get('content-type')?.split(';')[0] !==
    'application/x-www-form-urlencoded'
  )
    return forbidden()
  try {
    if (!sameOrigin()) return forbidden()
    const form = await readForm(request)
    if (!form) return new Response('Request too large\n', { status: 413 })
    const result = await signIn(
      form.get('username') ?? '',
      form.get('password') ?? '',
    )
    if (result === 'origin') return forbidden()
    return location(result === 'success' ? '/' : `/sign-in?notice=${result}`)
  } catch {
    return location('/sign-in?notice=unavailable')
  }
}

async function readForm(request: Request) {
  const reader = request.body?.getReader()
  const decoder = new TextDecoder()
  let text = ''
  let bytes = 0
  if (!reader) return new URLSearchParams()
  for (;;) {
    const { value, done } = await reader.read()
    if (done) return new URLSearchParams(text + decoder.decode())
    bytes += value.length
    if (bytes > 8192) {
      void reader.cancel().catch(() => {})
      return null
    }
    text += decoder.decode(value, { stream: true })
  }
}

export function signOutResponse() {
  return signOut()
    ? new Response(null, {
        status: 303,
        headers: {
          Location: '/sign-in',
          'Clear-Site-Data': '"cache", "storage"',
        },
      })
    : new Response('Forbidden\n', { status: 403 })
}
