import { type LucideIcon, Terminal } from 'lucide-react'
import type { ReactNode } from 'react'

export function Empty({
  title,
  children,
  icon: Icon = Terminal,
}: {
  title: string
  children?: ReactNode
  icon?: LucideIcon
}) {
  return (
    <div className="flex items-start gap-[.8rem] rounded-[7px] border border-dashed border-strong-line px-4 py-[1.45rem] text-[.88rem] text-muted">
      <Icon size={22} aria-hidden />
      <div>
        <strong className="text-[.96rem] text-empty-ink">{title}</strong>
        {children && <p className="mt-[.15rem]">{children}</p>}
      </div>
    </div>
  )
}
