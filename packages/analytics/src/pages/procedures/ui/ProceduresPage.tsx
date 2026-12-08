import { Link, useRouter } from '@tanstack/react-router'
import {
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  LockKeyhole,
  Search,
} from 'lucide-react'
import type { ProcedureCard, procedureSearch } from '@/entities/catalog'
import { ArchiveProcedure } from '@/features/manage-procedure-access'
import { Empty } from '@/shared/ui/Empty'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Pagination } from '@/shared/ui/Pagination'
import {
  button,
  filterForm,
  monospace,
  primaryButton,
  rowLink,
} from '@/shared/ui/styles'

export function ProceduresPage({
  search,
  rows,
  hasMore,
  canDelete,
}: {
  search: ReturnType<typeof procedureSearch>
  rows: ProcedureCard[]
  hasMore: boolean
  canDelete: boolean
}) {
  const router = useRouter()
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
          <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(min(100%,19rem),1fr))] gap-4 p-0">
            {rows.map((row) => (
              <li
                key={row.id}
                className={`relative flex min-w-0 flex-col rounded-[8px] border bg-surface p-4 ${row.protected ? 'border-accent' : 'border-line'}`}
              >
                {row.protected && (
                  <span className="absolute -top-px right-4 inline-flex -translate-y-1/2 items-center rounded-[4px] border-x border-accent bg-canvas px-2 py-0.5 text-accent">
                    <LockKeyhole size={15} aria-hidden />
                    <span className="sr-only">Protected procedure</span>
                  </span>
                )}
                <div className="flex items-start justify-between gap-2">
                  <h2 className="mb-2 min-w-0 wrap-anywhere">
                    <Link
                      className={rowLink}
                      to="/procedures/$procedureId"
                      params={{ procedureId: row.id }}
                    >
                      {row.slug} <ArrowUpRight size={14} aria-hidden />
                    </Link>
                  </h2>
                  {canDelete && (
                    <ArchiveProcedure
                      id={row.id}
                      slug={row.slug}
                      iconOnly
                      onArchived={() => router.invalidate()}
                    />
                  )}
                </div>
                {row.description && (
                  <p className="mb-4 line-clamp-3 text-[.86rem] wrap-anywhere text-muted">
                    {row.description}
                  </p>
                )}
                <div className="mt-auto border-t border-line pt-3 text-[.8rem] text-muted">
                  {row.active_version_id ? (
                    <Link
                      className="flex flex-wrap items-baseline justify-between gap-1"
                      to="/versions/$versionId"
                      params={{ versionId: row.active_version_id }}
                    >
                      Active version
                      <span className={monospace}>
                        {row.active_version_id.slice(0, 8)}
                      </span>
                    </Link>
                  ) : (
                    'No active version'
                  )}
                </div>
              </li>
            ))}
          </ul>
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
