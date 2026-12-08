import { Link } from '@tanstack/react-router'
import { ArrowUpRight } from 'lucide-react'
import type { ReactNode } from 'react'
import type { RunSummary } from '@/entities/catalog'
import { Status } from '@/entities/catalog/ui'
import { RecordsTable } from '@/shared/ui/RecordsTable'
import { rowLink } from '@/shared/ui/styles'
import { Timestamp } from '@/shared/ui/Timestamp'

export function RunTable({
  rows,
  empty,
}: {
  rows: RunSummary[]
  empty: ReactNode
}) {
  if (!rows.length) return empty
  return (
    <RecordsTable
      label="Runs"
      scrollLabel="Run records"
      className="mobile:[&_th]:px-[.55rem] mobile:[&_th]:py-3 mobile:[&_td]:px-[.55rem] mobile:[&_td]:py-3"
    >
      <thead>
        <tr>
          <th scope="col">Procedure</th>
          <th scope="col">Status</th>
          <th scope="col">
            Submitted{' '}
            <span className="ml-[.15rem] text-[.68rem] font-[650] text-muted">
              UTC
            </span>
          </th>
          <th scope="col" className="mobile:hidden">
            Run ID
          </th>
        </tr>
      </thead>
      <tbody>
        {rows.map((row) => (
          <tr key={row.id}>
            <td>
              <Link
                to="/runs/$runId"
                params={{ runId: row.id }}
                className={rowLink}
              >
                {row.slug}
                <ArrowUpRight size={13} aria-hidden />
              </Link>
            </td>
            <td>
              <Status status={row.status} />
            </td>
            <td>
              <Timestamp date={row.queued_at ?? row.started_at} compact />
            </td>
            <td className="font-mono text-[.85rem] text-muted mobile:hidden">
              {row.id}
            </td>
          </tr>
        ))}
      </tbody>
    </RecordsTable>
  )
}
