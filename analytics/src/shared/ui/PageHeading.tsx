import { ArrowDownLeft } from 'lucide-react'
import type { ReactNode } from 'react'

export function PageHeading({
  title,
  children,
  path,
}: {
  title: string
  children?: ReactNode
  path?: ReactNode
}) {
  return (
    <header className="mb-[34px] mobile:mb-[25px]">
      {path && (
        <nav
          className="mb-[18px] flex items-center gap-[.4rem] text-[.85rem]"
          aria-label="Breadcrumb"
        >
          <ArrowDownLeft size={15} aria-hidden />
          {path}
        </nav>
      )}
      <h1>{title}</h1>
      {children && (
        <p className="mt-[11px] max-w-[70ch] text-[.96rem] text-muted">
          {children}
        </p>
      )}
    </header>
  )
}
