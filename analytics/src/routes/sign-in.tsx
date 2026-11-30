import { createFileRoute, type SearchSchemaInput } from '@tanstack/react-router'
import { ArrowRight, ShieldCheck } from 'lucide-react'
import { guest } from '../functions'
import { sameOrigin, signIn } from '../server/auth.server'
import { Brand } from '../ui'

export const Route = createFileRoute('/sign-in')({
  validateSearch: (search: { notice?: 'limited' | 'invalid' | 'unavailable' } & SearchSchemaInput) => ({
    notice: search.notice === 'limited' || search.notice === 'invalid' || search.notice === 'unavailable' ? search.notice : undefined,
  }),
  beforeLoad: () => guest(),
  server: { handlers: {
    POST: async ({ request }) => {
      const location = (path: string) => new Response(null, { status: 303, headers: { Location: path } })
      const forbidden = () => new Response('Forbidden\n', { status: 403 })
      if (request.headers.get('content-type')?.split(';')[0] !== 'application/x-www-form-urlencoded') return forbidden()
      try {
        if (!sameOrigin()) return forbidden()
        const form = await readForm(request)
        if (!form) return new Response('Request too large\n', { status: 413 })
        const result = await signIn(form.get('username') ?? '', form.get('password') ?? '')
        if (result === 'origin') return forbidden()
        return location(result === 'success' ? '/' : '/sign-in?notice=' + result)
      } catch {
        return location('/sign-in?notice=unavailable')
      }
    },
  } },
  component: SignIn,
})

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

function SignIn() {
  const { notice } = Route.useSearch()
  const message = notice && {
    invalid: 'The username or password is incorrect.',
    limited: 'Too many sign-in attempts. Try again in one minute.',
    unavailable: 'Sign-in is temporarily unavailable. Try again shortly.',
  }[notice]
  return <div className="login-shell">
    <header><Brand /></header>
    <main className="login">
      <div className="login-icon"><ShieldCheck size={23} aria-hidden /></div>
      <h1>Sign in to Analytics</h1>
      <p>Use your Analytics administrator credentials.</p>
      {message && <p className="login-error" role="alert">{message}</p>}
      <form method="post" action="/sign-in">
        <label>Username<input name="username" type="text" autoComplete="username" required maxLength={64} /></label>
        <label>Password<input name="password" type="password" autoComplete="current-password" required maxLength={512} /></label>
        <button className="button primary" type="submit">Sign in <ArrowRight size={17} aria-hidden /></button>
      </form>
    </main>
  </div>
}
