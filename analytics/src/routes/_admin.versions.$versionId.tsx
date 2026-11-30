import { createFileRoute, Link } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import { loadVersion } from '../functions'
import { PageHeading, Payload, Timestamp } from '../ui'

export const Route = createFileRoute('/_admin/versions/$versionId')({
  loader: ({ params }) => loadVersion({ data: params.versionId }),
  component: Version,
})

function Version() {
  const row = Route.useLoaderData()
  return <>
    <PageHeading title={row.slug} path={<Link to="/procedures/$procedureId" params={{ procedureId: row.procedure_id }}>Procedure history</Link>}>Published version</PageHeading>
    <dl className="metadata">
      <div><dt>Version ID</dt><dd className="mono">{row.id}</dd></div>
      <div><dt>State</dt><dd>{row.is_active ? <span className="status succeeded"><span />Active</span> : 'Inactive'}</dd></div>
      <div><dt>Published (UTC)</dt><dd><Timestamp date={row.created_at} /></dd></div>
      <div><dt>Parent version ID</dt><dd>{row.parent_version_id
        ? <Link className="mono" to="/versions/$versionId" params={{ versionId: row.parent_version_id }}>{row.parent_version_id}</Link>
        : 'First version'}</dd></div>
      <div><dt>Content digest</dt><dd className="mono">{row.content_digest}</dd></div>
      <div><dt>Executions</dt><dd><Link className="text-link" to="/runs" search={{ q: row.id }}>View runs <ArrowRight size={15} aria-hidden /></Link></dd></div>
    </dl>
    <div className="payloads">
      <Payload title="Manifest" body={row.manifest} />
      <Payload title="Source" body={row.source} kind="source" />
    </div>
  </>
}
