import { KeyRound } from 'lucide-react'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import {
  maxSecretBytes,
  maxSlugLength,
  type SecretOperation,
  type SecretSlot,
  type SetupState,
  secretValuePattern,
  setupCredential,
  setupPath,
  slugPattern,
  versionIdPattern,
} from '@/features/manage-procedure-secrets'
import { Brand } from '@/shared/ui/Brand'
import { button, monospace, primaryButton } from '@/shared/ui/styles'

const messages = {
  saved: 'Secret saved.',
  removed: 'Secret removed.',
  'invite-invalid':
    'This invitation is invalid, expired, or already used. Ask your administrator for a new link.',
  unauthorized:
    'Your setup session has expired. Ask your administrator for a new link.',
  forbidden:
    'Your invitation does not grant access to this procedure version. Ask your administrator to check the grant.',
  missing:
    'No accessible procedure matches that slug. Check the slug. Ask your administrator to grant the invitation’s agent token access to the exact version.',
  'invalid-version':
    'Enter the version UUID, or leave it blank to use the active version.',
  invalid: 'Enter a bearer credential with no spaces, then try again.',
  conflict:
    'This procedure changed. Review the current secret slots and try again.',
  limited: 'Too many requests. Wait a moment and try again.',
  unavailable: 'Secret setup is temporarily unavailable. Try again shortly.',
}

export function setupNotice(value: unknown): keyof typeof messages | undefined {
  return typeof value === 'string' && Object.hasOwn(messages, value)
    ? (value as keyof typeof messages)
    : undefined
}

export function ProcedureSecretsPage({
  state,
  slug,
  version = '',
  notice,
}: {
  state: SetupState
  slug: string
  version?: string
  notice?: keyof typeof messages
}) {
  const invite = useRef<string>(null)
  const hiddenInvitation = useRef<HTMLInputElement>(null)
  const [hasInvitation, setHasInvitation] = useState(false)
  const needsInvitation =
    'needsInvitation' in state ||
    ('error' in state && state.error === 'unauthorized')
  const messageType =
    'invalidVersion' in state
      ? 'invalid-version'
      : (notice ?? ('error' in state ? state.error : undefined))
  const selectedVersion = version === 'invalid' ? '' : version
  const message =
    messageType === 'missing' && selectedVersion
      ? 'No accessible version matches that procedure and UUID. Check both fields. Ask your administrator to grant the invitation’s agent token access to that version.'
      : messageType && messages[messageType]
  const success = messageType === 'saved' || messageType === 'removed'

  useEffect(() => {
    const url = new URL(window.location.href)
    const fragment = url.hash.slice(1)
    if (!setupCredential(fragment, 'invitation')) return
    invite.current = fragment
    url.hash = ''
    window.history.replaceState(window.history.state, '', url)
    setHasInvitation(true)
  }, [])

  function accept(event: FormEvent<HTMLFormElement>) {
    if (!invite.current || !hiddenInvitation.current) {
      event.preventDefault()
      return
    }
    hiddenInvitation.current.value = invite.current
    invite.current = null
  }

  return (
    <div className="min-h-dvh bg-sidebar">
      <header className="px-[clamp(20px,5vw,64px)] py-[26px]">
        <Brand />
      </header>
      <main className="mx-auto mt-[clamp(12px,4vh,44px)] w-[min(calc(100%_-_2rem),690px)] pb-12">
        <div className="rounded-t-[10px] border border-line bg-catalog p-6 mobile:p-4">
          <div className="flex items-start gap-3">
            <div className="grid size-10 shrink-0 place-items-center rounded-[7px] bg-brand text-brand-ink">
              <KeyRound size={20} aria-hidden />
            </div>
            <div>
              <h1 className="text-[clamp(1.48rem,4vw,2rem)]">
                Configure procedure secrets
              </h1>
              {slug && (
                <p className={`${monospace} mt-1 text-muted wrap-anywhere`}>
                  {slug}
                </p>
              )}
            </div>
          </div>
        </div>
        <div className="grid gap-5 rounded-b-[10px] border-x border-b border-line bg-surface p-6 mobile:p-4">
          {message && (
            <p
              role={success ? 'status' : 'alert'}
              className={`rounded-md px-3 py-2 text-[.9rem] ${success ? 'bg-succeeded-bg text-succeeded' : 'bg-failed-bg text-failed'}`}
            >
              {message}
            </p>
          )}
          {hasInvitation ? (
            <form
              method="post"
              action={setupPath}
              onSubmit={accept}
              className="grid justify-items-start gap-3"
            >
              <input type="hidden" name="intent" value="accept" />
              <input type="hidden" name="slug" value={slug} />
              {selectedVersion && (
                <input type="hidden" name="version" value={selectedVersion} />
              )}
              <input type="hidden" name="invitation" ref={hiddenInvitation} />
              <p>
                Accept this one-time invitation to set up credentials for your
                procedures.
              </p>
              <button type="submit" className={primaryButton}>
                Accept invitation
              </button>
            </form>
          ) : needsInvitation ? (
            <p>Ask your administrator for a one-time invitation link.</p>
          ) : (
            <>
              <form
                method="get"
                action={setupPath}
                className="grid max-w-[25rem] justify-items-start gap-3"
              >
                <label className="w-full">
                  Procedure slug
                  <input
                    name="slug"
                    required
                    defaultValue={slug}
                    maxLength={maxSlugLength}
                    pattern={slugPattern}
                    autoCapitalize="none"
                    spellCheck={false}
                  />
                </label>
                <label className="w-full">
                  Version ID (optional)
                  <input
                    name="version"
                    className="font-mono"
                    defaultValue={selectedVersion}
                    maxLength={36}
                    pattern={versionIdPattern}
                    placeholder="Active version"
                    autoCapitalize="none"
                    spellCheck={false}
                  />
                </label>
                <button type="submit" className={button}>
                  Open procedure
                </button>
              </form>
              {'data' in state &&
                (state.data.slots.length ? (
                  <section aria-labelledby="secret-slots-heading">
                    <div className="mb-3 grid gap-1">
                      <h2 id="secret-slots-heading">Your secret slots</h2>
                      <p className="max-w-[65ch] text-[.86rem] text-muted">
                        You can replace a saved value at any time. Analytics
                        only shows whether a value has been saved.
                      </p>
                      {!state.data.approved && (
                        <p className="text-[.86rem] text-unknown">
                          An administrator still needs to approve this version
                          before it can use these secrets.
                        </p>
                      )}
                    </div>
                    <ul className="m-0 list-none divide-y divide-line rounded-[7px] border border-line p-0">
                      {state.data.slots.map((slot) => (
                        <SecretSlotRow
                          key={slot.name}
                          slug={slug}
                          versionId={state.data.version_id}
                          selectedVersion={selectedVersion}
                          approved={state.data.approved}
                          slot={slot}
                          operations={state.data.operations.filter(
                            (operation) => operation.secret === `$${slot.name}`,
                          )}
                        />
                      ))}
                    </ul>
                  </section>
                ) : (
                  <p>This procedure version does not require secrets.</p>
                ))}
              <form method="post" action={setupPath}>
                <button
                  type="submit"
                  className={button}
                  name="intent"
                  value="sign-out"
                >
                  End setup session
                </button>
              </form>
            </>
          )}
        </div>
      </main>
    </div>
  )
}

function SecretSlotRow({
  slug,
  versionId,
  selectedVersion,
  approved,
  slot,
  operations,
}: {
  slug: string
  versionId: string
  selectedVersion: string
  approved: boolean
  slot: SecretSlot
  operations: SecretOperation[]
}) {
  return (
    <li className="grid gap-3 p-4">
      <div className="flex flex-wrap items-baseline gap-2">
        <h3 className={`${monospace} mb-0 wrap-anywhere`}>{slot.name}</h3>
        <span
          className={`rounded-sm px-2 py-0.5 text-[.75rem] font-[650] ${slot.configured ? 'bg-succeeded-bg text-succeeded' : 'bg-unknown-bg text-unknown'}`}
        >
          {slot.configured ? 'Configured' : 'Missing'}
        </span>
      </div>
      {operations.length > 0 && (
        <dl className="m-0 grid gap-1 text-[.84rem]">
          {operations.map((operation) => (
            <div className="grid gap-1" key={operation.name}>
              <dt className="font-[580] text-muted">
                {operation.name} sends the secret to
              </dt>
              <dd className="m-0 font-mono wrap-anywhere">
                <strong>GET</strong> {operation.url}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {approved && (
        <form
          method="post"
          action={setupPath}
          autoComplete="off"
          className="flex flex-wrap items-end gap-2"
        >
          <input type="hidden" name="slug" value={slug} />
          <input type="hidden" name="name" value={slot.name} />
          <input type="hidden" name="version_id" value={versionId} />
          {selectedVersion && (
            <input type="hidden" name="version" value={selectedVersion} />
          )}
          <input type="hidden" name="intent" value="save" />
          <label className="min-w-[min(100%,13rem)] flex-1">
            <span className="sr-only">New value for {slot.name}</span>
            <input
              type="password"
              name="value"
              required
              maxLength={maxSecretBytes}
              pattern={secretValuePattern}
              title="Use a bearer credential with no spaces."
              autoComplete="off"
              placeholder="Enter secret value"
            />
          </label>
          <button type="submit" className={primaryButton}>
            {slot.configured ? 'Replace secret' : 'Save secret'}
          </button>
        </form>
      )}
      {approved && slot.configured && (
        <details className="text-[.84rem]">
          <summary className="cursor-pointer text-muted">Remove secret</summary>
          <form
            method="post"
            action={setupPath}
            className="mt-2 grid justify-items-start gap-2 rounded-md bg-failed-bg p-3"
          >
            <input type="hidden" name="slug" value={slug} />
            <input type="hidden" name="name" value={slot.name} />
            <input type="hidden" name="version_id" value={versionId} />
            {selectedVersion && (
              <input type="hidden" name="version" value={selectedVersion} />
            )}
            <p>
              Runs that use this secret will fail until you save a new value.
            </p>
            <button
              type="submit"
              className={button}
              name="intent"
              value="remove"
            >
              Remove {slot.name}
            </button>
          </form>
        </details>
      )}
    </li>
  )
}
