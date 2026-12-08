import type { ReactNode } from 'react'
import type { RunSummary } from '../model/records'

const statusColors = {
  queued: 'bg-neutral-status-bg text-neutral-status',
  succeeded: 'bg-succeeded-bg text-succeeded',
  running: 'bg-running-bg text-running',
  failed: 'bg-failed-bg text-failed',
  unknown: 'bg-unknown-bg text-unknown',
}

export function Status({
  status,
  children = status,
}: {
  status: RunSummary['status']
  children?: ReactNode
}) {
  return (
    <span
      className={`inline-flex items-center gap-[.4rem] rounded-[4px] px-[.47rem] py-[.21rem] text-[.75rem] font-[660] whitespace-nowrap capitalize ${statusColors[status] ?? 'bg-neutral-status-bg text-neutral-status'}`}
    >
      <span className="size-[.4rem] rounded-full bg-current" />
      {children}
    </span>
  )
}
