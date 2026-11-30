import { Check, Copy, Terminal } from 'lucide-react'
import { useState } from 'react'
import { CodeBlock } from '@/shared/ui/CodeBlock'
import { button } from '@/shared/ui/styles'

export function VersionSource({ source }: { source: string }) {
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
      <h2 className="mb-3" id="source-heading">
        Source
      </h2>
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
        <CodeBlock
          label="JavaScript source"
          text={source}
          language="javascript"
        />
      </div>
    </section>
  )
}
