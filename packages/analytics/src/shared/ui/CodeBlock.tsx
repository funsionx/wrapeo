import { highlight } from '@/shared/lib/code'

export function CodeBlock({
  text,
  language,
  label,
}: {
  text: string
  language: 'json' | 'javascript'
  label: string
}) {
  return (
    <section
      aria-label={label}
      // biome-ignore lint/a11y/noNoninteractiveTabindex: Keyboard users can focus and scroll long code and JSON.
      tabIndex={0}
      className="code-syntax min-w-0 max-w-full max-h-[28rem] overflow-auto px-4 py-[.85rem] focus-visible:outline-offset-[-3px]"
    >
      <pre className="whitespace-pre font-mono text-[.84rem]/[1.65]">
        <code className="[font:inherit]">
          {highlight(text, language).map((token) =>
            token.className ? (
              <span className={token.className} key={token.offset}>
                {token.text}
              </span>
            ) : (
              token.text
            ),
          )}
        </code>
      </pre>
    </section>
  )
}
