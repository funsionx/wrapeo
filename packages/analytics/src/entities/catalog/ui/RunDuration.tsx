import { Clock3 } from 'lucide-react'
import type { RunSummary } from '../model/records'

export function RunDuration({ row }: { row: RunSummary }) {
  if (!row.started_at || !row.finished_at)
    return <span className="text-muted">—</span>
  const seconds = (row.finished_at.getTime() - row.started_at.getTime()) / 1000
  return (
    <span className="inline-flex items-center gap-1 tabular-nums">
      <Clock3 size={14} aria-hidden /> {seconds.toFixed(3)} s
    </span>
  )
}
