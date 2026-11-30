import { createFileRoute, Link } from '@tanstack/react-router'
import { loadRun } from '../functions'
import { PageHeading, Payload, RunDuration, Status, Timestamp } from '../ui'

export const Route = createFileRoute('/_admin/runs/$runId')({
  loader: ({ params }) => loadRun({ data: params.runId }),
  component: Run,
})

function Run() {
  const row = Route.useLoaderData()
  return <>
    <PageHeading title={row.slug} path={<Link to="/runs">Runs</Link>}>Run details</PageHeading>
    <dl className="metadata">
      <div><dt>Run ID</dt><dd className="mono">{row.id}</dd></div>
      <div><dt>Status</dt><dd><Status status={row.status} /></dd></div>
      <div><dt>Procedure</dt><dd><Link to="/procedures/$procedureId" params={{ procedureId: row.procedure_id }}>{row.slug}</Link></dd></div>
      <div><dt>Pinned version ID</dt><dd><Link className="mono" to="/versions/$versionId" params={{ versionId: row.version_id }}>{row.version_id}</Link></dd></div>
      <div><dt>Executor</dt><dd>{row.executor_kind}</dd></div>
      <div><dt>Started (UTC)</dt><dd><Timestamp date={row.started_at} /></dd></div>
      <div><dt>Deadline (UTC)</dt><dd><Timestamp date={row.deadline_at} /></dd></div>
      <div><dt>Finished (UTC)</dt><dd><Timestamp date={row.finished_at} /></dd></div>
      <div><dt>Duration</dt><dd><RunDuration row={row} /></dd></div>
    </dl>
    <div className="payloads">
      {row.error !== null && <Payload title="Error" body={row.error} />}
      <Payload title="Input" body={row.input} />
      <Payload title="Output" body={row.output} absent={row.status === 'running' ? 'This run is still running.' : 'This run has no stored output.'} />
      {row.error === null && <Payload title="Error" body={row.error} absent="This run has no stored error." />}
    </div>
  </>
}
