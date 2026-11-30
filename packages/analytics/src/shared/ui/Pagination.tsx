import { ArrowLeft, ArrowRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { disabledButton } from '@/shared/ui/styles'

export function Pagination({
  page,
  previous,
  next,
}: {
  page: number
  previous?: ReactNode
  next?: ReactNode
}) {
  return (
    <nav
      className="mt-[16px] flex flex-wrap items-center justify-between gap-[.65rem] text-[.86rem] text-muted"
      aria-label="Pagination"
    >
      <span>Page {page}</span>
      <div className="flex gap-[.45rem]">
        {previous ?? (
          <span className={disabledButton}>
            <ArrowLeft size={15} aria-hidden /> Previous
          </span>
        )}
        {next ?? (
          <span className={disabledButton}>
            Next <ArrowRight size={15} aria-hidden />
          </span>
        )}
      </div>
    </nav>
  )
}
