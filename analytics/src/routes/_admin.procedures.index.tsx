import { createFileRoute, Link } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, ArrowUpRight, Search } from 'lucide-react'
import { loadProcedures } from '../functions'
import { procedureSearch } from '../search'
import { Empty, PageHeading, Pagination } from '../ui'

export const Route = createFileRoute('/_admin/procedures/')({
  validateSearch: procedureSearch,
  loaderDeps: ({ search }) => search,
  loader: ({ deps }) => loadProcedures({ data: deps }),
  component: Procedures,
})

function Procedures() {
  const search = Route.useSearch()
  const { rows, hasMore } = Route.useLoaderData()
  return <>
    <PageHeading title="Procedures">Find a procedure and inspect its active version or publication history.</PageHeading>
    <section aria-label="Procedure records">
      <form className="filters" method="get" action="/procedures" key={search.q}>
        <label>Procedure slug<input name="q" defaultValue={search.q} maxLength={100} placeholder="e.g. weather-outlook" /></label>
        <button className="button primary" type="submit"><Search size={16} aria-hidden /> Filter</button>
        {search.q && <Link to="/procedures" className="button">Clear</Link>}
      </form>
      {rows.length ? <div className="table-scroll" tabIndex={0} aria-label="Scrollable records"><table aria-label="Procedures">
        <thead><tr><th scope="col">Procedure</th><th scope="col">Active version ID</th><th scope="col">Procedure ID</th></tr></thead>
        <tbody>{rows.map((row) => <tr key={row.id}>
          <td><Link className="row-link" to="/procedures/$procedureId" params={{ procedureId: row.id }}>{row.slug}<ArrowUpRight size={13} aria-hidden /></Link></td>
          <td>{row.active_version_id
            ? <Link className="mono" to="/versions/$versionId" params={{ versionId: row.active_version_id }}>{row.active_version_id}</Link>
            : <span className="muted">No active version</span>}</td>
          <td className="mono muted">{row.id}</td>
        </tr>)}</tbody>
      </table></div> : <Empty title={search.q ? 'No procedures match this filter' : search.page > 1 ? 'No procedures on this page' : 'No procedures published'}>
        {search.q ? 'Try another slug or clear the filter.' : search.page === 1 && 'Published procedures appear here.'}
      </Empty>}
      <Pagination page={search.page}
        previous={search.page > 1 && <Link className="button" to="/procedures" search={{ ...search, page: search.page - 1 }}><ArrowLeft size={15} aria-hidden /> Previous</Link> || undefined}
        next={hasMore && <Link className="button" to="/procedures" search={{ ...search, page: search.page + 1 }}>Next <ArrowRight size={15} aria-hidden /></Link> || undefined}
      />
    </section>
  </>
}
