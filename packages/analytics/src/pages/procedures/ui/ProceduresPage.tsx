import { Link } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, ArrowUpRight, Search } from 'lucide-react'
import type { Procedure, procedureSearch } from '@/entities/catalog'
import { Empty } from '@/shared/ui/Empty'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Pagination } from '@/shared/ui/Pagination'
import { RecordsTable } from '@/shared/ui/RecordsTable'
import {
  button,
  filterForm,
  monospace,
  mutedMonospace,
  primaryButton,
  rowLink,
} from '@/shared/ui/styles'

export function ProceduresPage({
  search,
  rows,
  hasMore,
}: {
  search: ReturnType<typeof procedureSearch>
  rows: Procedure[]
  hasMore: boolean
}) {
  return (
    <>
      <PageHeading title="Procedures">
        Find a procedure and inspect its active version or publication history.
      </PageHeading>
      <section aria-label="Procedure records">
        <form
          className={filterForm}
          method="get"
          action="/procedures"
          key={search.q}
        >
          <label>
            Procedure slug
            <input
              name="q"
              defaultValue={search.q}
              maxLength={100}
              placeholder="e.g. weather-outlook"
            />
          </label>
          <button className={`${primaryButton} justify-center`} type="submit">
            <Search size={16} aria-hidden /> Filter
          </button>
          {search.q && (
            <Link to="/procedures" className={button}>
              Clear
            </Link>
          )}
        </form>
        {rows.length ? (
          <RecordsTable label="Procedures" scrollLabel="Scrollable records">
            <thead>
              <tr>
                <th scope="col">Procedure</th>
                <th scope="col">Active version ID</th>
                <th scope="col">Procedure ID</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.id}>
                  <td>
                    <Link
                      className={rowLink}
                      to="/procedures/$procedureId"
                      params={{ procedureId: row.id }}
                    >
                      {row.slug}
                      <ArrowUpRight size={13} aria-hidden />
                    </Link>
                  </td>
                  <td>
                    {row.active_version_id ? (
                      <Link
                        className={monospace}
                        to="/versions/$versionId"
                        params={{ versionId: row.active_version_id }}
                      >
                        {row.active_version_id}
                      </Link>
                    ) : (
                      <span className="text-muted">No active version</span>
                    )}
                  </td>
                  <td className={mutedMonospace}>{row.id}</td>
                </tr>
              ))}
            </tbody>
          </RecordsTable>
        ) : (
          <Empty
            title={
              search.q
                ? 'No procedures match this filter'
                : search.page > 1
                  ? 'No procedures on this page'
                  : 'No procedures published'
            }
          >
            {search.q
              ? 'Try another slug or clear the filter.'
              : search.page === 1 && 'Published procedures appear here.'}
          </Empty>
        )}
        <Pagination
          page={search.page}
          previous={
            (search.page > 1 && (
              <Link
                className={button}
                to="/procedures"
                search={{ ...search, page: search.page - 1 }}
              >
                <ArrowLeft size={15} aria-hidden /> Previous
              </Link>
            )) ||
            undefined
          }
          next={
            (hasMore && (
              <Link
                className={button}
                to="/procedures"
                search={{ ...search, page: search.page + 1 }}
              >
                Next <ArrowRight size={15} aria-hidden />
              </Link>
            )) ||
            undefined
          }
        />
      </section>
    </>
  )
}
