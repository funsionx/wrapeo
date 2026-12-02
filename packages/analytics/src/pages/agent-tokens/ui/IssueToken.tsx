import { Check, Copy, KeyRound } from 'lucide-react'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import {
  agentScopes,
  createToken,
  type IssuedAgentToken,
  maxTokenNameLength,
  maxTokenTtl,
  tokenIssue,
} from '@/features/manage-agent-tokens'
import { button, primaryButton } from '@/shared/ui/styles'

const permissions = {
  'catalog:read': 'Find and fetch procedures',
  'runs:execute': 'Start, finish, and inspect this token’s own runs',
  'versions:publish':
    'Publish versions and candidates. The first version of a new procedure becomes active.',
  'versions:activate': 'Switch the active version of an existing procedure',
}

function TokenReceipt({
  issued,
  onDone,
}: {
  issued: IssuedAgentToken
  onDone: () => void
}) {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => heading.current?.focus(), [])

  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>(
    'idle',
  )

  async function copy() {
    try {
      await navigator.clipboard.writeText(issued.token)
      setCopyState('copied')
    } catch {
      setCopyState('failed')
    }
  }

  return (
    <section
      aria-labelledby="token-receipt"
      className="min-w-0 rounded-[8px] border border-catalog-line bg-catalog p-4"
    >
      <h2
        id="token-receipt"
        className="mb-2 flex items-center gap-2"
        ref={heading}
        tabIndex={-1}
      >
        <Check size={18} aria-hidden /> Token created
      </h2>
      <p className="mb-3 text-[.9rem] text-muted">
        Save the token for <strong>{issued.credential.name}</strong> as{' '}
        <code className="font-mono">WRAPEO_TOKEN</code> in your agent’s secret
        store. You’ll see this value only now.
      </p>
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] gap-2 narrow:grid-cols-1">
        <input
          aria-label="New agent token"
          className="min-w-0 font-mono text-[.86rem]"
          readOnly
          value={issued.token}
          spellCheck={false}
          autoComplete="off"
        />
        <button
          type="button"
          className={button}
          aria-label="Copy token"
          onClick={copy}
        >
          {copyState === 'copied' ? (
            <Check size={15} aria-hidden />
          ) : (
            <Copy size={15} aria-hidden />
          )}
          {copyState === 'copied' ? 'Copied' : 'Copy token'}
        </button>
      </div>
      <p
        role="status"
        className={
          copyState === 'failed' ? 'mt-2 text-[.86rem] text-failed' : 'sr-only'
        }
      >
        {copyState === 'failed'
          ? 'Could not copy the token. Select the value and copy it manually.'
          : copyState === 'copied'
            ? 'Token copied'
            : ''}
      </p>
      <button type="button" className={`${button} mt-3`} onClick={onDone}>
        Done
      </button>
    </section>
  )
}

export function IssueToken({ onIssued }: { onIssued: () => void }) {
  const [issued, setIssued] = useState<IssuedAgentToken>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string>()

  async function issue(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const input = tokenIssue({
      name: form.get('name'),
      scopes: form.getAll('scope'),
      ttl_days: Number(form.get('ttl_days')),
    })

    if (!input) {
      setError(
        'Use a name of up to 80 characters, select at least one scope, and choose 1 to 90 days.',
      )
      return
    }

    setError(undefined)
    setPending(true)
    const result = await createToken(input)
    setPending(false)
    if ('error' in result) {
      setError(result.error)
    } else {
      setIssued(result.data)
      onIssued()
    }
  }

  if (issued)
    return <TokenReceipt issued={issued} onDone={() => setIssued(undefined)} />
  return (
    <section
      aria-labelledby="issue-token"
      className="rounded-[8px] border border-line bg-surface p-4"
    >
      <h2 id="issue-token" className="mb-4 flex items-center gap-2">
        <KeyRound size={18} aria-hidden /> Create a token
      </h2>
      <form
        method="post"
        action="/agent-tokens"
        className="grid gap-4"
        onSubmit={issue}
      >
        <fieldset
          disabled={pending}
          className="m-0 grid min-w-0 grid-cols-[2fr_1fr] gap-4 border-0 p-0 narrow:grid-cols-1"
        >
          <label>
            Token name
            <input
              name="name"
              required
              maxLength={maxTokenNameLength * 2}
              placeholder="e.g. Release agent"
            />
          </label>
          <label>
            Expires in (days)
            <input
              name="ttl_days"
              type="number"
              min={1}
              max={maxTokenTtl}
              step={1}
              defaultValue={7}
              required
            />
          </label>
        </fieldset>
        <fieldset
          disabled={pending}
          className="m-0 grid min-w-0 grid-cols-2 gap-3 border-0 p-0 mobile:grid-cols-1"
        >
          <legend className="mb-2 text-[.84rem] font-[605]">Permissions</legend>
          {agentScopes.map((scope, index) => (
            <label key={scope} className="flex items-start gap-2">
              <input
                type="checkbox"
                name="scope"
                value={scope}
                defaultChecked={index < 2}
                className="mt-[.18rem] size-4 min-h-0 shrink-0 cursor-pointer p-0 accent-accent"
              />
              <span>
                {scope}
                <span className="block font-[450] text-muted">
                  {permissions[scope]}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
        {error && (
          <p role="alert" className="text-[.86rem] text-failed">
            {error}
          </p>
        )}
        <button
          type="submit"
          className={`${primaryButton} justify-self-start disabled:opacity-65`}
          disabled={pending}
        >
          {pending ? 'Creating token…' : 'Create token'}
        </button>
      </form>
    </section>
  )
}
