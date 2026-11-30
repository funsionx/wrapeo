import { Check, Copy, Pencil, Terminal } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { CandidateEditor } from '@/features/publish-candidate'
import { CodeBlock } from '@/shared/ui/CodeBlock'
import { button } from '@/shared/ui/styles'

export function VersionSource({
  parent,
  source,
  canPublish,
}: {
  parent: string
  source: string
  canPublish: boolean
}) {
  const [editing, setEditing] = useState(false)
  const editButton = useRef<HTMLButtonElement>(null)
  const restoreFocus = useRef(false)

  useEffect(() => {
    if (!editing && restoreFocus.current) {
      restoreFocus.current = false
      editButton.current?.focus()
    }
  }, [editing])

  function cancel() {
    restoreFocus.current = true
    setEditing(false)
  }

  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>(
    'idle',
  )

  async function copy() {
    try {
      await navigator.clipboard.writeText(source)
      setCopyState('copied')
    } catch {
      setCopyState('failed')
    }
  }

  return (
    <section className="mt-8 min-w-0" aria-labelledby="source-heading">
      <header className="mb-3 flex items-center justify-between gap-3">
        <h2 id="source-heading">Source</h2>
        {canPublish && !editing && (
          <button
            type="button"
            className={button}
            ref={editButton}
            onClick={() => setEditing(true)}
          >
            <Pencil size={15} aria-hidden /> Edit source
          </button>
        )}
      </header>
      <div className="min-w-0 overflow-hidden rounded-[8px] border border-line bg-surface">
        <header className="flex items-center justify-between gap-2 border-b border-line bg-table-head px-4 py-2">
          <div className="inline-flex items-center gap-2 text-[.84rem] text-muted">
            <Terminal size={17} aria-hidden /> JavaScript
          </div>
          <button
            type="button"
            className={`${button} min-h-[34px]`}
            aria-label="Copy source"
            onClick={copy}
          >
            {copyState === 'copied' ? (
              <Check size={15} aria-hidden />
            ) : (
              <Copy size={15} aria-hidden />
            )}
            {copyState === 'copied' ? 'Copied' : 'Copy'}
          </button>
        </header>
        <div
          role="status"
          className={
            copyState === 'failed'
              ? 'px-4 pt-3 text-[.84rem] text-failed'
              : 'sr-only'
          }
        >
          {copyState === 'copied'
            ? 'Copied'
            : copyState === 'failed'
              ? 'Could not copy the source. Select and copy the code manually.'
              : ''}
        </div>
        {editing && canPublish ? (
          <CandidateEditor parent={parent} source={source} onCancel={cancel} />
        ) : (
          <CodeBlock
            label="JavaScript source"
            text={source}
            language="javascript"
          />
        )}
      </div>
    </section>
  )
}
