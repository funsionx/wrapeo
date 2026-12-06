import { Link, useRouter } from '@tanstack/react-router'
import { LockKeyhole } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import type { Procedure, VersionSummary } from '@/entities/catalog'
import type { AgentTokenPage } from '@/features/manage-agent-tokens'
import {
  type AccessResult,
  type ProcedureAccess as AccessState,
  updateAccess,
} from '@/features/manage-procedure-access'
import { button, monospace, primaryButton } from '@/shared/ui/styles'

export type LoadTokens = (
  cursor: string,
) => Promise<{ data: AgentTokenPage } | { error: string }>
type ChangeAccess = (
  method: 'PUT' | 'DELETE',
  body: { protected: boolean } | { versionId: string; tokenId: string },
) => Promise<void>

function GrantForm({
  active,
  rows,
  loadTokens,
  change,
  busy,
}: {
  active: string | null
  rows: VersionSummary[]
  loadTokens: LoadTokens
  change: ChangeAccess
  busy: boolean
}) {
  const [choices, setChoices] = useState<AgentTokenPage>()
  const [cursor, setCursor] = useState('')
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState(false)
  const activeTokens =
    choices?.tokens.filter(
      (token) =>
        !token.revoked_at &&
        Date.parse(token.expires_at) > Date.now() &&
        (token.scopes.includes('catalog:read') ||
          token.scopes.includes('runs:execute')),
    ) ?? []
  const versions = rows.filter((version) => version.id !== active)

  async function browse(next: string) {
    setLoading(true)
    setLoadError(false)
    try {
      const result = await loadTokens(next)
      if ('data' in result) {
        setChoices(result.data)
        setCursor(next)
      } else {
        setLoadError(true)
      }
    } catch {
      setLoadError(true)
    } finally {
      setLoading(false)
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const versionId = form.get('version')
    const tokenId = form.get('token')
    if (
      typeof versionId === 'string' &&
      typeof tokenId === 'string' &&
      versionId &&
      tokenId
    ) {
      void change('PUT', { versionId, tokenId })
    }
  }

  if (!active && !rows.length)
    return (
      <p className="text-[.86rem] text-muted">
        Open a page of publication history to choose a version.
      </p>
    )

  return (
    <form className="grid gap-3" onSubmit={submit}>
      <div className="grid grid-cols-2 gap-3 mobile:grid-cols-1">
        <label>
          Version to grant
          <select name="version" disabled={busy}>
            {active && <option value={active}>Active · {active}</option>}
            {versions.map((version) => (
              <option key={version.id} value={version.id}>
                {version.id}
              </option>
            ))}
          </select>
        </label>
        {choices && (
          <label>
            Agent token
            <select
              name="token"
              disabled={busy || loading || !activeTokens.length}
              key={cursor}
            >
              {activeTokens.map((token) => (
                <option key={token.id} value={token.id}>
                  {token.name} · {token.id.slice(0, 8)}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      {loadError && (
        <p role="alert" className="text-[.86rem] text-failed">
          Could not load agent tokens. Try again.
        </p>
      )}
      {choices && !activeTokens.length && (
        <p className="text-[.86rem] text-muted">
          No usable tokens on this page.
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        {!choices && (
          <button
            type="button"
            className={button}
            disabled={busy || loading}
            onClick={() => {
              void browse('')
            }}
          >
            {loading ? 'Loading tokens…' : 'Browse agent tokens'}
          </button>
        )}
        {!!activeTokens.length && (
          <button
            type="submit"
            className={`${primaryButton} justify-center`}
            disabled={busy || loading}
          >
            Grant access
          </button>
        )}
        {cursor && (
          <button
            type="button"
            className={button}
            disabled={busy || loading}
            onClick={() => {
              void browse('')
            }}
          >
            Newest tokens
          </button>
        )}
        {choices?.next_cursor && (
          <button
            type="button"
            className={button}
            disabled={busy || loading}
            onClick={() => {
              void browse(choices.next_cursor ?? '')
            }}
          >
            Older tokens
          </button>
        )}
      </div>
    </form>
  )
}

export function ProcedureAccess({
  procedure,
  rows,
  result,
  loadTokens,
}: {
  procedure: Procedure
  rows: VersionSummary[]
  result?: AccessResult<AccessState | null>
  loadTokens: LoadTokens
}) {
  const router = useRouter()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [announcement, setAnnouncement] = useState('')
  const [confirmPublic, setConfirmPublic] = useState(false)
  const access = result && 'data' in result ? result.data : null
  const protectedNow = access?.protected ?? procedure.protected
  const protectionEnabled =
    access?.protectionEnabled ?? procedure.protection_enabled
  const grantableVersions = protectionEnabled
    ? rows
    : rows.filter((row) => row.uses_credentials)
  const grantableActive = protectedNow ? procedure.active_version_id : null
  const showGrants =
    protectionEnabled ||
    grantableActive ||
    grantableVersions.length > 0 ||
    Boolean(access?.grants.length)
  const secretProtection =
    (protectedNow && !protectionEnabled) ||
    rows.some((row) => row.uses_credentials)

  const change: ChangeAccess = async (method, body) => {
    setBusy(true)
    setError(undefined)
    setAnnouncement('')
    try {
      const failure = await updateAccess(procedure.id, method, body)
      if (failure) {
        setError(failure)
        return
      }
      setConfirmPublic(false)
      await router.invalidate()
      setAnnouncement(
        'protected' in body
          ? 'Protection updated.'
          : method === 'DELETE'
            ? 'Access revoked.'
            : 'Access granted.',
      )
    } catch {
      setError('Could not refresh the access settings. Reload this page.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section
      className="mb-[30px] grid gap-4 rounded-[8px] border border-line bg-surface p-4"
      aria-labelledby="procedure-protection"
    >
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 id="procedure-protection" className="flex items-center gap-2">
            {protectedNow && <LockKeyhole size={17} aria-hidden />} Protection
          </h2>
          <p className="mt-1 text-[.86rem] text-muted">
            {protectedNow ? 'Protected' : 'Public'}
          </p>
        </div>
        {access && (
          <button
            type="button"
            className={button}
            disabled={busy || confirmPublic}
            onClick={() => {
              if (protectionEnabled) setConfirmPublic(true)
              else void change('PUT', { protected: true })
            }}
          >
            {protectionEnabled
              ? 'Turn off procedure-wide protection'
              : 'Protect all versions'}
          </button>
        )}
      </header>
      {secretProtection && (
        <p className="text-[.86rem] text-muted">
          Versions with secrets always require an individual grant.
        </p>
      )}
      {result && !access && (
        <p role="alert" className="text-[.86rem] text-failed">
          Could not load access settings.{' '}
          <button
            className={button}
            type="button"
            onClick={() => {
              void router.invalidate()
            }}
          >
            Try again
          </button>
        </p>
      )}
      <p className="sr-only" role="status">
        {announcement}
      </p>
      {error && (
        <p role="alert" className="text-[.86rem] text-failed">
          {error}
        </p>
      )}
      {confirmPublic && (
        <div className="grid gap-3 rounded-[6px] border border-line bg-table-head p-3">
          <p className="text-[.86rem]">
            Turning off procedure-wide protection clears grants for versions
            without secrets. Versions with secrets keep their grants.
          </p>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className={button}
              disabled={busy}
              onClick={() => setConfirmPublic(false)}
            >
              Cancel
            </button>
            <button
              type="button"
              className={button}
              disabled={busy}
              onClick={() => {
                void change('PUT', { protected: false })
              }}
            >
              Turn off protection and clear grants
            </button>
          </div>
        </div>
      )}
      {access && showGrants && (
        <>
          <div className="grid gap-2 border-t border-line pt-4">
            <h3 className="mb-0">Version grants</h3>
            <p className="text-[.86rem] text-muted">
              Each grant applies to one exact version. Switching the active
              version leaves existing grants unchanged.
            </p>
            <GrantForm
              active={grantableActive}
              rows={grantableVersions}
              loadTokens={loadTokens}
              change={change}
              busy={busy}
            />
          </div>
          {access.grants.length ? (
            <ul
              aria-label="Current version grants"
              className="m-0 list-none divide-y divide-line border-y border-line p-0"
            >
              {access.grants.map((grant) => (
                <li
                  key={`${grant.versionId}/${grant.tokenId}`}
                  className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 py-3 narrow:grid-cols-1"
                >
                  <div className="min-w-0 wrap-anywhere">
                    <strong>{grant.agentName}</strong>
                    <div className={monospace}>Token {grant.tokenId}</div>
                    <div className={monospace}>
                      <Link
                        to="/versions/$versionId"
                        params={{ versionId: grant.versionId }}
                      >
                        {grant.versionId}
                      </Link>
                      {grant.versionId === procedure.active_version_id
                        ? ' · Active version'
                        : ''}
                    </div>
                  </div>
                  <button
                    type="button"
                    className={`${button} justify-self-start`}
                    aria-label={`Revoke ${grant.agentName} access to version ${grant.versionId}`}
                    disabled={busy}
                    onClick={() => {
                      void change('DELETE', {
                        versionId: grant.versionId,
                        tokenId: grant.tokenId,
                      })
                    }}
                  >
                    Revoke access
                  </button>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-[.86rem] text-muted">No version grants yet.</p>
          )}
        </>
      )}
    </section>
  )
}
