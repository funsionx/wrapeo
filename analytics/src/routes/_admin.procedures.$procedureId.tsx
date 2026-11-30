import { createFileRoute, Link } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, ArrowUpRight } from 'lucide-react'
import { loadVersions } from '../functions'
import { pageSearch } from '../search'
import { Empty, PageHeading, Pagination, Timestamp } from '../ui'

export const Route = createFileRoute('/_admin/procedures/$procedureId')({
  validateSearch: pageSearch,
  loaderDeps: ({ search }) => search,
  loader: ({ params, deps }) => loadVersions({ data: { id: params.procedureId, page: deps.page } }),
  component: Procedure,
})

function Procedure() {
  const { page } = Route.useSearch()
  const params = Route.useParams()
  const { procedure, rows, hasMore } = Route.useLoaderData()
  return <>
    <PageHeading title={procedure.slug} path={<Link to="/procedures">Procedures</Link>}>Publication history and active version.</PageHeading>
    <dl className="metadata">
      <div><dt>Procedure ID</dt><dd className="mono">{procedure.id}</dd></div>
      <div><dt>Active version</dt><dd>{procedure.active_version_id
        ? <Link className="mono" to="/versions/$versionId" params={{ versionId: procedure.active_version_id }}>{procedure.active_version_id}</Link>
        : 'No active version'}</dd></div>
    </dl>
    <section aria-labelledby="version-history">
      <header className="section-heading"><h2 id="version-history">Version history</h2></header>
      {rows.length ? <div className="table-scroll" tabIndex={0} aria-label="Scrollable records"><table aria-label="Version history">
        <thead><tr><th scope="col">Version ID</th><th scope="col">State</th><th scope="col">Published <span className="table-note">UTC</span></th></tr></thead>
        <tbody>{rows.map((row) => <tr key={row.id}>
          <td><Link className="row-link mono" to="/versions/$versionId" params={{ versionId: row.id }}>{row.id}<ArrowUpRight size={13} aria-hidden /></Link></td>
          <td>{row.is_active ? <span className="status succeeded"><span />Active</span> : <span className="muted">Inactive</span>}</td>
          <td><Timestamp date={row.created_at} /></td>
        </tr>)}</tbody>
      </table></div> : <Empty title={page > 1 ? 'No versions on this page' : 'No versions published'} />}
      <Pagination page={page}
        previous={page > 1 && <Link className="button" to="/procedures/$procedureId" params={params} search={{ page: page - 1 }}><ArrowLeft size={15} aria-hidden /> Previous</Link> || undefined}
        next={hasMore && <Link className="button" to="/procedures/$procedureId" params={params} search={{ page: page + 1 }}>Next <ArrowRight size={15} aria-hidden /></Link> || undefined}
      />
    </section>
  </>
}
