import { useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useState } from 'react'
import { button, primaryButton } from '@/shared/ui/styles'
import { submitCandidate } from '../api/publish'
import { publicationErrorText } from '../model/publication'

const SourceEditor = lazy(() => import('./SourceEditor'))

export function CandidateEditor({
  parent,
  source,
  onCancel,
}: {
  parent: string
  source: string
  onCancel: () => void
}) {
  const navigate = useNavigate()
  const [draft, setDraft] = useState(source)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string>()
  const [candidate, setCandidate] = useState<string>()

  async function publish() {
    setPending(true)
    setError(undefined)
    try {
      const result = await submitCandidate(parent, draft)
      if (!result.id) {
        setError(result.error)
        return
      }
      setCandidate(result.id)
      await navigate({
        to: '/versions/$versionId',
        params: { versionId: result.id },
      })
    } catch {
      setError(publicationErrorText.unavailable)
    } finally {
      setPending(false)
    }
  }

  return (
    <>
      <Suspense
        fallback={
          <p className="p-4 text-[.86rem] text-muted" role="status">
            Loading editor…
          </p>
        }
      >
        <SourceEditor
          source={source}
          disabled={pending || Boolean(candidate)}
          onChange={setDraft}
        />
      </Suspense>
      <footer className="grid gap-3 border-t border-line px-4 py-3">
        {error && (
          <p role="alert" className="text-[.86rem] text-failed">
            {error}
          </p>
        )}
        {candidate ? (
          <a className="justify-self-start" href={`/versions/${candidate}`}>
            Open published candidate
          </a>
        ) : (
          <div className="flex flex-wrap justify-end gap-2">
            <button
              type="button"
              className={`${button} disabled:opacity-60`}
              onClick={onCancel}
              disabled={pending}
            >
              Cancel
            </button>
            <button
              type="button"
              className={`${primaryButton} justify-center disabled:cursor-default disabled:opacity-60`}
              onClick={publish}
              disabled={pending || draft === source || !draft}
            >
              {pending ? 'Publishing…' : 'Publish candidate'}
            </button>
          </div>
        )}
      </footer>
    </>
  )
}
