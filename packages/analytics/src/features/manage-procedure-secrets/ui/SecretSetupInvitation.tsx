import { Copy, Link2 } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { button, primaryButton } from '@/shared/ui/styles'
import { Timestamp } from '@/shared/ui/Timestamp'
import { createInvitation } from '../api/administration'
import {
  maxSlugLength,
  procedureSlug,
  setupPath,
  setupVersion,
  slugPattern,
  versionIdPattern,
} from '../model/secrets'

export function SecretSetupInvitation({
  tokenId,
  slug,
  version = '',
}: {
  tokenId: string
  slug: string
  version?: string
}) {
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<{ message: string; procedure?: string }>()
  const [link, setLink] = useState<{ url: string; expires: string }>()
  const [copied, setCopied] = useState(false)

  async function issue(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const slugInput = form.get('slug')
    const selected = procedureSlug(slugInput)
    const versionId = setupVersion(form.get('version'))
    if (
      (slugInput && !selected) ||
      versionId === 'invalid' ||
      (versionId && !selected)
    ) {
      setError({
        message:
          'Enter a procedure slug to target a version, and check its version UUID.',
      })
      return
    }
    setPending(true)
    setError(undefined)
    try {
      const result = await createInvitation(tokenId, {
        ...(selected ? { procedure_slug: selected } : {}),
        ...(versionId ? { version_id: versionId } : {}),
      })
      if ('error' in result) {
        setError({
          message:
            result.error === 'grant-required'
              ? 'Grant this token access to the selected version in Version grants, then create the invitation again.'
              : 'Could not find a version with secrets. Check the procedure slug and version UUID.',
          procedure: selected ?? undefined,
        })
        return
      }
      const url = new URL(setupPath, window.location.origin)
      if (selected) {
        url.searchParams.set('slug', selected)
        const pinned = result.data.version_id ?? versionId
        if (pinned) url.searchParams.set('version', pinned)
      }
      url.hash = result.data.invitation
      setLink({ url: url.href, expires: result.data.expires_at })
    } catch {
      setError({ message: 'Could not create an invitation. Try again.' })
    } finally {
      setPending(false)
    }
  }

  async function copy() {
    if (!link) return
    setError(undefined)
    try {
      await navigator.clipboard.writeText(link.url)
      setCopied(true)
    } catch {
      setError({ message: 'Select and copy the link from the field.' })
    }
  }

  if (!open)
    return (
      <button className={button} type="button" onClick={() => setOpen(true)}>
        <Link2 size={16} aria-hidden /> Invite for secret setup
      </button>
    )

  function close() {
    setOpen(false)
    setLink(undefined)
    setError(undefined)
    setCopied(false)
  }

  return (
    <div className="col-span-full grid gap-3 rounded-[6px] border border-line bg-catalog p-4">
      {link ? (
        <>
          <label>
            One-time setup link
            <input
              className="font-mono"
              readOnly
              value={link.url}
              onFocus={(event) => event.currentTarget.select()}
            />
          </label>
          <p className="text-[.84rem] text-muted">
            Share only with the person setting up secrets. Expires{' '}
            <Timestamp date={new Date(link.expires)} /> UTC.
          </p>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={primaryButton} onClick={copy}>
              <Copy size={15} aria-hidden /> {copied ? 'Copied' : 'Copy link'}
            </button>
            <button type="button" className={button} onClick={close}>
              Done
            </button>
          </div>
        </>
      ) : (
        <form className="grid gap-3" onSubmit={issue}>
          <p className="text-[.86rem] text-muted">
            The recipient can manage their own secrets for procedures this token
            can run.
          </p>
          <label className="max-w-[28rem]">
            Procedure slug (optional)
            <input
              name="slug"
              defaultValue={slug}
              pattern={slugPattern}
              maxLength={maxSlugLength}
              autoCapitalize="none"
            />
          </label>
          <label className="max-w-[28rem]">
            Version ID (optional)
            <input
              name="version"
              defaultValue={version}
              pattern={versionIdPattern}
              maxLength={36}
              placeholder="Active version"
              autoCapitalize="none"
              spellCheck={false}
            />
          </label>
          <div className="flex flex-wrap gap-2">
            <button type="submit" className={primaryButton} disabled={pending}>
              {pending ? 'Creating…' : 'Create one-time link'}
            </button>
            <button
              type="button"
              className={button}
              disabled={pending}
              onClick={close}
            >
              Cancel
            </button>
          </div>
        </form>
      )}
      {error && (
        <p role="alert" className="text-[.84rem] text-failed">
          {error.message}
          {error.procedure && (
            <>
              {' '}
              <a href={`/procedures?q=${encodeURIComponent(error.procedure)}`}>
                Find procedure
              </a>
            </>
          )}
        </p>
      )}
    </div>
  )
}
