import type { ReactNode } from 'react'

const recordsTable =
  'w-full border-collapse text-left text-[.86rem] [&_thead]:bg-table-head [&_th]:whitespace-nowrap [&_th]:font-[650] [&_th]:text-table-ink [&_th]:px-[.95rem] [&_th]:py-[.85rem] [&_td]:px-[.95rem] [&_td]:py-[.85rem] [&_td]:border-t [&_td]:border-line [&_td_time]:whitespace-nowrap [&_td_time]:tabular-nums [&_tbody_tr:hover]:bg-row-hover'
const tableScroll =
  'overflow-x-auto rounded-[8px] border border-line bg-surface focus-visible:outline-offset-2'

export function RecordsTable({
  label,
  scrollLabel,
  className = '',
  children,
}: {
  label: string
  scrollLabel: string
  className?: string
  children: ReactNode
}) {
  return (
    <section
      className={tableScroll}
      // biome-ignore lint/a11y/noNoninteractiveTabindex: Keyboard users can focus and scroll wide records.
      tabIndex={0}
      aria-label={scrollLabel}
    >
      <table className={`${recordsTable} ${className}`} aria-label={label}>
        {children}
      </table>
    </section>
  )
}
