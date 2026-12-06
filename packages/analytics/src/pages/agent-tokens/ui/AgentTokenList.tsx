import { Link } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import { useState } from 'react'
import {
  type AgentToken,
  type AgentTokenPage,
  revokeToken,
} from '@/features/manage-agent-tokens'
import { SecretSetupInvitation } from '@/features/manage-procedure-secrets'
import { ConfirmAction } from '@/shared/ui/ConfirmAction'
import { Empty } from '@/shared/ui/Empty'
import { button, sectionHeading, textLink } from '@/shared/ui/styles'
import { Timestamp } from '@/shared/ui/Timestamp'

function TokenRow({
  token,
  procedure,
  version,
}: {
  token: AgentToken
  procedure: string
  version: string
}) {
  const [localRevokedAt, setRevokedAt] = useState<string>()
  const revokedAt = token.revoked_at ?? localRevokedAt
  const [confirming, setConfirming] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string>()
  const expires = new Date(token.expires_at)
  const expired = expires.getTime() <= Date.now()
  const status = revokedAt ? 'Revoked' : expired ? 'Expired' : 'Active'

  async function revoke() {
    setPending(true)
    setError(undefined)
    const result = await revokeToken(token.id)
    setPending(false)
    if ('error' in result) {
      setError(result.error)
    } else {
      setRevokedAt(result.data.revoked_at)
      setConfirming(false)
    }
  }

  return (
    <li className="grid min-w-0 gap-3 p-4">
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-4 narrow:grid-cols-1 narrow:gap-2">
        <div className="min-w-0">
          <div className="mb-1 flex flex-wrap items-center gap-2">
            <h3 className="mb-0 wrap-anywhere">{token.name}</h3>
            <span
              className={`rounded-[4px] px-2 py-0.5 text-[.75rem] font-[650] ${status === 'Active' ? 'bg-succeeded-bg text-succeeded' : 'bg-neutral-status-bg text-neutral-status'}`}
            >
              {status}
            </span>
          </div>
          <p className="mb-1 text-[.82rem] text-muted">
            <Timestamp date={new Date(token.created_at)} /> to{' '}
            <Timestamp date={expires} /> UTC
          </p>
          <ul
            aria-label="Permissions"
            className="m-0 flex list-none flex-wrap gap-1 p-0"
          >
            {token.scopes.map((scope) => (
              <li
                key={scope}
                className="rounded-[4px] bg-table-head px-2 py-0.5 font-mono text-[.75rem] text-ink"
              >
                {scope}
              </li>
            ))}
          </ul>
        </div>
        {status === 'Active' && !confirming && (
          <button
            type="button"
            className={`${button} justify-self-start`}
            aria-label={`Revoke ${token.name}`}
            onClick={() => setConfirming(true)}
          >
            Revoke
          </button>
        )}
      </div>
      {status === 'Active' &&
        !confirming &&
        token.scopes.includes('runs:execute') && (
          <div className="grid justify-items-start [&>div]:w-full">
            <SecretSetupInvitation
              tokenId={token.id}
              slug={procedure}
              version={version}
            />
          </div>
        )}
      {confirming && (
        <div className="rounded-[6px] border border-line bg-table-head p-3">
          <p className="mb-3 text-[.86rem]">
            Any agent using this token will lose access immediately.
          </p>
          {error && (
            <p role="alert" className="mb-3 text-[.86rem] text-failed">
              {error}
            </p>
          )}
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className={button}
              disabled={pending}
              onClick={() => {
                setConfirming(false)
                setError(undefined)
              }}
            >
              Cancel
            </button>
            <button
              type="button"
              className={`${button} bg-failed-bg text-failed hover:bg-failed-bg hover:text-failed disabled:opacity-65`}
              disabled={pending}
              onClick={revoke}
            >
              {pending ? 'Revoking…' : 'Revoke token'}
            </button>
          </div>
        </div>
      )}
      <span className="sr-only" role="status">
        {revokedAt && !token.revoked_at ? 'Token revoked' : ''}
      </span>
    </li>
  )
}

export function AgentTokenList({
  data,
  cursor,
  procedure,
  version,
  onClear,
  announcement,
}: {
  data: AgentTokenPage
  cursor: string
  procedure: string
  version: string
  onClear: () => Promise<string | null>
  announcement: string
}) {
  return (
    <section aria-labelledby="listed-tokens">
      <header className={`${sectionHeading} flex-wrap`}>
        <h2 id="listed-tokens">Issued tokens</h2>
        <div className="flex flex-wrap items-center gap-3">
          {cursor && (
            <Link
              className={textLink}
              to="/agent-tokens"
              search={{ procedure, version }}
            >
              Newest tokens
            </Link>
          )}
          <ConfirmAction label="Clear revoked tokens" action={onClear}>
            Remove all revoked tokens from the agent token list. Historical runs
            still identify their original owners.
          </ConfirmAction>
        </div>
      </header>
      {announcement && (
        <p role="status" className="mb-3 text-[.86rem] text-muted">
          {announcement}
        </p>
      )}
      {data.tokens.length ? (
        <ul className="m-0 list-none divide-y divide-line rounded-[8px] border border-line bg-surface p-0">
          {data.tokens.map((token) => (
            <TokenRow
              key={token.id}
              token={token}
              procedure={procedure}
              version={version}
            />
          ))}
        </ul>
      ) : (
        <Empty title={cursor ? 'No more tokens' : 'No tokens issued yet'} />
      )}
      {data.next_cursor && (
        <Link
          className={`${textLink} mt-3`}
          to="/agent-tokens"
          search={{ cursor: data.next_cursor, procedure, version }}
        >
          Older tokens <ArrowRight size={15} aria-hidden />
        </Link>
      )}
    </section>
  )
}
