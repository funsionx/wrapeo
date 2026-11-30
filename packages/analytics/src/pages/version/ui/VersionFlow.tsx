import { Link } from '@tanstack/react-router'
import { ArrowDown, ArrowRight } from 'lucide-react'
import type { VersionInspection } from '@/entities/catalog'
import logo from '@/shared/assets/wrapeo-logo.svg?url'
import { formatJson } from '@/shared/lib/code'
import { CodeBlock } from '@/shared/ui/CodeBlock'
import { manifestSchemas } from '../model/manifest'

function FlowCard({
  title,
  text,
  absent,
}: {
  title: string
  text?: string
  absent: string
}) {
  return (
    <article className="min-w-0 overflow-hidden rounded-[8px] border border-line bg-surface">
      <h3 className="mb-0 border-b border-line bg-table-head px-4 py-3">
        {title}
      </h3>
      {text === undefined ? (
        <p className="px-4 py-[.85rem] text-[.86rem] text-muted">{absent}</p>
      ) : (
        <CodeBlock label={`${title} JSON`} language="json" text={text} />
      )}
    </article>
  )
}

function FlowArrow() {
  return (
    <div className="grid place-items-center text-accent" aria-hidden="true">
      <ArrowRight className="mobile:hidden" size={20} />
      <ArrowDown className="hidden mobile:block" size={20} />
    </div>
  )
}

export function VersionFlow({
  manifest,
  example,
}: {
  manifest: string
  example: VersionInspection['example']
}) {
  const values = example
    ? {
        input: formatJson(example.input),
        output:
          example.output === null ? undefined : formatJson(example.output),
      }
    : manifestSchemas(manifest)

  return (
    <section className="mt-8 min-w-0" aria-labelledby="data-flow">
      <h2 id="data-flow">Input → Wrapeo → Output</h2>
      <p className="mt-1 mb-4 text-[.88rem] text-muted">
        {example ? (
          <>
            Example from the{' '}
            <Link to="/runs/$runId" params={{ runId: example.id }}>
              latest successful run
            </Link>
            .
          </>
        ) : (
          'Field types from this version’s manifest. No successful runs recorded yet.'
        )}
      </p>
      <div className="grid grid-cols-[minmax(0,1fr)_26px_minmax(112px,.44fr)_26px_minmax(0,1fr)] items-stretch gap-2 mobile:grid-cols-1">
        <FlowCard
          title="Input"
          text={values.input}
          absent="No input schema defined."
        />
        <FlowArrow />
        <div className="grid min-h-[126px] place-content-center justify-items-center rounded-[8px] bg-[#152b22] px-3 py-2 text-[#e4ffae]">
          <img
            src={logo}
            className="size-[83px]"
            width={83}
            height={83}
            alt=""
          />
          <span className="text-[.86rem] font-[650]">Wrapeo</span>
        </div>
        <FlowArrow />
        <FlowCard
          title="Output"
          text={values.output}
          absent={example ? 'No stored output.' : 'No output schema defined.'}
        />
      </div>
    </section>
  )
}
