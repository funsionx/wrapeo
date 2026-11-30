import { ArrowRight, ShieldCheck } from 'lucide-react'
import { Brand } from '@/shared/ui/Brand'
import { primaryButton } from '@/shared/ui/styles'

export function SignInPage({
  notice,
}: {
  notice?: 'limited' | 'invalid' | 'unavailable'
}) {
  const message =
    notice &&
    {
      invalid: 'The username or password is incorrect.',
      limited: 'Too many sign-in attempts. Try again in one minute.',
      unavailable: 'Sign-in is temporarily unavailable. Try again shortly.',
    }[notice]
  return (
    <div className="grid min-h-dvh content-start bg-sidebar">
      <header className="px-[clamp(20px,5vw,64px)] py-[26px]">
        <Brand />
      </header>
      <main className="mx-auto mt-[clamp(28px,10vh,108px)] mb-[30px] w-[min(calc(100%_-_2rem),430px)] rounded-[12px] border border-line bg-surface p-[30px]">
        <div className="mb-[20px] grid size-[42px] place-items-center rounded-[8px] bg-active text-accent">
          <ShieldCheck size={23} aria-hidden />
        </div>
        <h1 className="text-[1.98rem]">Sign in to Analytics</h1>
        <p className="mt-[11px] max-w-[70ch] text-[.96rem] text-muted">
          Use your Analytics administrator credentials.
        </p>
        {message && (
          <p
            className="mt-[11px] max-w-[70ch] rounded-[5px] bg-failed-bg px-3 py-[.62rem] text-[.96rem] text-failed"
            role="alert"
          >
            {message}
          </p>
        )}
        <form
          className="mt-[1.55rem] grid gap-[1.1rem]"
          method="post"
          action="/sign-in"
        >
          <label>
            Username
            <input
              name="username"
              type="text"
              autoComplete="username"
              required
              maxLength={64}
            />
          </label>
          <label>
            Password
            <input
              name="password"
              type="password"
              autoComplete="current-password"
              required
              maxLength={512}
            />
          </label>
          <button
            className={`${primaryButton} mt-[.15rem] justify-between`}
            type="submit"
          >
            Sign in <ArrowRight size={17} aria-hidden />
          </button>
        </form>
      </main>
    </div>
  )
}
