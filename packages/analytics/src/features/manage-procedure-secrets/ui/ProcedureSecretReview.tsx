import { Link } from '@tanstack/react-router'
import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import {
  monospace,
  primaryButton,
  sectionHeading,
  textLink,
} from '@/shared/ui/styles'
import { approveVersion } from '../api/administration'
import type { ProcedureSecrets, SecretResult } from '../model/secrets'

export function ProcedureSecretReview({
  slug,
  result,
}: {
  slug: string
  result: SecretResult<ProcedureSecrets>
}) {
  if ('error' in result && result.error === 'missing') return null
  if ('data' in result && result.data.slots.length === 0) return null
  return (
    <section className="my-8" aria-labelledby="procedure-secrets-heading">
      <header className={sectionHeading}>
        <h2 id="procedure-secrets-heading">
          <ShieldCheck size={18} aria-hidden /> Procedure secrets
        </h2>
      </header>
      {'data' in result ? (
        <VersionReview
          key={result.data.version_id}
          slug={slug}
          data={result.data}
        />
      ) : (
        <p
          role="status"
          className="rounded-md border border-line p-4 text-muted"
        >
          Could not load secret requirements. Refresh to try again.
        </p>
      )}
    </section>
  )
}

function VersionReview({
  slug,
  data,
}: {
  slug: string
  data: ProcedureSecrets
}) {
  const [approved, setApproved] = useState(data.approved)
  const [pending, setPending] = useState(false)
  const [failed, setFailed] = useState(false)

  async function approve() {
    setPending(true)
    setFailed(false)
    try {
      await approveVersion(slug, data.version_id)
      setApproved(true)
    } catch {
      setFailed(true)
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="overflow-hidden rounded-[8px] border border-line bg-surface">
      <div className="grid gap-3 border-b border-line bg-catalog p-4">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <p
            role="status"
            className={
              approved ? 'font-[650] text-succeeded' : 'font-[650] text-unknown'
            }
          >
            {approved ? 'Approved' : 'Approval required'}
          </p>
          <Link
            className={textLink}
            to="/agent-tokens"
            search={{ procedure: slug, version: data.version_id }}
          >
            Create a setup invitation
          </Link>
        </div>
        <p className="max-w-[65ch] text-[.86rem] text-muted">
          Review where this version sends credentials and which response fields
          it can read.
        </p>
        <dl className="grid gap-1 text-[.82rem]">
          <div className="flex flex-wrap gap-x-3">
            <dt className="text-muted">Version</dt>
            <dd className="m-0 font-mono wrap-anywhere">{data.version_id}</dd>
          </div>
          {data.slots.map(({ name, configured }) => (
            <div className="flex flex-wrap gap-x-3" key={name}>
              <dt className={monospace}>{name}</dt>
              <dd
                className={configured ? 'm-0 text-succeeded' : 'm-0 text-muted'}
              >
                {configured ? 'Configured by a person' : 'Missing'}
              </dd>
            </div>
          ))}
        </dl>
      </div>
      <ul
        aria-label="Credentialed operations"
        className="m-0 list-none divide-y divide-line p-0"
      >
        {data.operations.map((operation) => (
          <li key={operation.name} className="grid gap-2 p-4">
            <h3 className="mb-0">{operation.name}</h3>
            <p className={monospace}>
              <strong>GET</strong>{' '}
              <span className="wrap-anywhere">{operation.url}</span>
            </p>
            <dl className="grid grid-cols-3 gap-3 text-[.84rem] mobile:grid-cols-1 mobile:gap-1">
              <div>
                <dt className="text-muted">Bearer secret</dt>
                <dd className="m-0 wrap-anywhere">{operation.secret}</dd>
              </div>
              <div>
                <dt className="text-muted">Query parameters</dt>
                <dd className="m-0 wrap-anywhere">
                  {operation.query.join(', ') || 'None'}
                </dd>
              </div>
              <div>
                <dt className="text-muted">Response fields</dt>
                <dd className="m-0 wrap-anywhere">
                  {operation.fields.join(', ')}
                </dd>
              </div>
            </dl>
          </li>
        ))}
      </ul>
      {!approved && (
        <div className="grid justify-items-start gap-2 border-t border-line p-4">
          {failed && (
            <p role="alert" className="text-failed">
              Could not approve this version. Refresh and try again.
            </p>
          )}
          <button
            type="button"
            className={primaryButton}
            disabled={pending}
            onClick={approve}
          >
            {pending ? 'Approving…' : 'Approve this version'}
          </button>
        </div>
      )}
    </div>
  )
}
