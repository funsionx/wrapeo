import { createFileRoute, Link } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, Search } from 'lucide-react'
import { loadRuns } from '../functions'
import { runSearch, runStatuses } from '../search'
import { Empty, PageHeading, Pagination, RunTable } from '../ui'

export const Route = createFileRoute('/_admin/runs/')({
  validateSearch: runSearch,
  loaderDeps: ({ search }) => search,
  loader: ({ deps }) => loadRuns({ data: deps }),
  component: Runs,
})

function Runs() {
  const search = Route.useSearch()
  const { rows, hasMore } = Route.useLoaderData()
  const filtered = Boolean(search.q || search.status || search.from || search.to)
  const reversedDates = search.from && search.to && search.from > search.to
  return <>
    <PageHeading title="Runs">Inspect outcomes, payloads, and the exact version that ran.</PageHeading>
    <section aria-label="Run records">
      <form className="filters" method="get" action="/runs" key={[search.q, search.status, search.from, search.to].join('/')}>
        <label>Procedure slug or ID<input name="q" defaultValue={search.q} maxLength={100} placeholder="Slug, run ID, version ID, or procedure ID" /></label>
        <label>Status<select name="status" defaultValue={search.status}><option value="">All statuses</option>
          {runStatuses.map((status) => <option value={status} key={status}>{status}</option>)}</select></label>
        <label>From (UTC)<input type="date" name="from" min="1000-01-01" max="9999-12-31" defaultValue={search.from} /></label>
        <label>Through (UTC)<input type="date" name="to" min="1000-01-01" max="9999-12-31" defaultValue={search.to} /></label>
        <button className="button primary" type="submit"><Search size={16} aria-hidden /> Filter</button>
        {filtered && <Link to="/runs" className="button">Clear</Link>}
      </form>
      <RunTable rows={rows} empty={reversedDates
        ? <Empty title="Check the date range">The through date must be on or after the from date.</Empty>
        : <Empty title={filtered ? 'No runs match these filters' : search.page > 1 ? 'No runs on this page' : 'No runs recorded'}>
          {filtered ? 'Change the search term, status, or date range.' : search.page === 1 && 'Executions appear here after a procedure starts.'}
        </Empty>} />
      <Pagination page={search.page}
        previous={search.page > 1 && <Link className="button" to="/runs" search={{ ...search, page: search.page - 1 }}><ArrowLeft size={15} aria-hidden /> Previous</Link> || undefined}
        next={hasMore && <Link className="button" to="/runs" search={{ ...search, page: search.page + 1 }}>Next <ArrowRight size={15} aria-hidden /></Link> || undefined}
      />
    </section>
  </>
}
