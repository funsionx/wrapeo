import { Braces, Terminal } from 'lucide-react'

export function Payload({
  title,
  body,
  kind = 'json',
  absent,
}: {
  title: string
  body: string | null
  kind?: 'json' | 'source'
  absent?: string
}) {
  const id = title.toLowerCase().replaceAll(' ', '-')
  return (
    <section
      className="overflow-hidden rounded-[8px] border border-line bg-surface"
      aria-labelledby={id}
    >
      <header className="flex items-center justify-between border-b border-line bg-table-head px-[.95rem] py-3">
        <h2 className="text-[.92rem]" id={id}>
          {title}
        </h2>
        <span className="text-muted">
          {kind === 'json' ? (
            <Braces size={14} aria-label="JSON" />
          ) : (
            <Terminal size={14} aria-label="Source text" />
          )}
        </span>
      </header>
      {body === null ? (
        <p className="p-4 text-[.89rem] text-muted">{absent}</p>
      ) : (
        <section
          className="max-h-[32rem] overflow-auto p-4 font-mono text-[.84rem]/[1.62] whitespace-pre-wrap wrap-anywhere [scrollbar-color:var(--color-strong-line)_var(--color-scroll-track)] focus-visible:outline-offset-[-3px]"
          // biome-ignore lint/a11y/noNoninteractiveTabindex: Keyboard users can focus and scroll the payload.
          tabIndex={0}
          aria-label={`${title} contents`}
        >
          <pre className="[font:inherit] [white-space:inherit]">
            <code className="[font:inherit]">{body}</code>
          </pre>
        </section>
      )}
    </section>
  )
}
