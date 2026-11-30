import { Link } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, Search } from 'lucide-react'
import type { RunSummary, runSearch } from '@/entities/catalog'
import { runStatuses } from '@/entities/catalog'
import { Empty } from '@/shared/ui/Empty'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Pagination } from '@/shared/ui/Pagination'
import { button, filterForm, primaryButton } from '@/shared/ui/styles'
import { RunTable } from '@/widgets/run-table'

export function RunsPage({
  search,
  rows,
  hasMore,
}: {
  search: ReturnType<typeof runSearch>
  rows: RunSummary[]
  hasMore: boolean
}) {
  const filtered = Boolean(
    search.q || search.status || search.from || search.to,
  )
  const reversedDates = search.from && search.to && search.from > search.to
  return (
    <>
      <PageHeading title="Runs">
        Inspect outcomes, payloads, and the exact version that ran.
      </PageHeading>
      <section aria-label="Run records">
        {search.version && (
          <p className="mb-4 text-[.86rem] text-muted">
            Version{' '}
            <Link
              to="/versions/$versionId"
              params={{ versionId: search.version }}
            >
              {search.version}
            </Link>
            {' · '}
            <Link to="/runs" search={{ ...search, version: '', page: 1 }}>
              Show all versions
            </Link>
          </p>
        )}
        <form
          className={filterForm}
          method="get"
          action="/runs"
          key={[search.q, search.status, search.from, search.to].join('/')}
        >
          {search.version && (
            <input type="hidden" name="version" value={search.version} />
          )}
          <label>
            Procedure slug or ID
            <input
              name="q"
              defaultValue={search.q}
              maxLength={100}
              placeholder="Slug, run ID, version ID, or procedure ID"
            />
          </label>
          <label>
            Status
            <select name="status" defaultValue={search.status}>
              <option value="">All statuses</option>
              {runStatuses.map((status) => (
                <option value={status} key={status}>
                  {status}
                </option>
              ))}
            </select>
          </label>
          <label>
            From (UTC)
            <input
              type="date"
              name="from"
              min="1000-01-01"
              max="9999-12-31"
              defaultValue={search.from}
            />
          </label>
          <label>
            Through (UTC)
            <input
              type="date"
              name="to"
              min="1000-01-01"
              max="9999-12-31"
              defaultValue={search.to}
            />
          </label>
          <button className={`${primaryButton} justify-center`} type="submit">
            <Search size={16} aria-hidden /> Filter
          </button>
          {filtered && (
            <Link
              to="/runs"
              search={{ version: search.version }}
              className={button}
            >
              Clear
            </Link>
          )}
        </form>
        <RunTable
          rows={rows}
          empty={
            reversedDates ? (
              <Empty title="Check the date range">
                The through date must be on or after the from date.
              </Empty>
            ) : (
              <Empty
                title={
                  filtered
                    ? 'No runs match these filters'
                    : search.page > 1
                      ? 'No runs on this page'
                      : search.version
                        ? 'No runs recorded for this version'
                        : 'No runs recorded'
                }
              >
                {filtered
                  ? 'Change the search term, status, or date range.'
                  : search.page === 1 &&
                    !search.version &&
                    'Executions appear here after a procedure starts.'}
              </Empty>
            )
          }
        />
        <Pagination
          page={search.page}
          previous={
            (search.page > 1 && (
              <Link
                className={button}
                to="/runs"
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
                to="/runs"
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
