import { Link } from '@tanstack/react-router'
import type { Run as RunRecord } from '@/entities/catalog'
import { RunDuration, Status } from '@/entities/catalog/ui'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Payload } from '@/shared/ui/Payload'
import { metadata, monospace } from '@/shared/ui/styles'
import { Timestamp } from '@/shared/ui/Timestamp'

export function RunPage({ row }: { row: RunRecord }) {
  return (
    <>
      <PageHeading title={row.slug} path={<Link to="/runs">Runs</Link>}>
        Run details
      </PageHeading>
      <dl className={metadata}>
        <div>
          <dt>Run ID</dt>
          <dd className={monospace}>{row.id}</dd>
        </div>
        <div>
          <dt>Status</dt>
          <dd>
            <Status status={row.status} />
          </dd>
        </div>
        <div>
          <dt>Procedure</dt>
          <dd>
            <Link
              to="/procedures/$procedureId"
              params={{ procedureId: row.procedure_id }}
            >
              {row.slug}
            </Link>
          </dd>
        </div>
        <div>
          <dt>Pinned version ID</dt>
          <dd>
            <Link
              className={monospace}
              to="/versions/$versionId"
              params={{ versionId: row.version_id }}
            >
              {row.version_id}
            </Link>
          </dd>
        </div>
        <div>
          <dt>Executor</dt>
          <dd>{row.executor_kind}</dd>
        </div>
        {row.queued_at && (
          <div>
            <dt>Queued (UTC)</dt>
            <dd>
              <Timestamp date={row.queued_at} />
            </dd>
          </div>
        )}
        <div>
          <dt>Started (UTC)</dt>
          <dd>
            <Timestamp date={row.started_at} />
          </dd>
        </div>
        <div>
          <dt>Deadline (UTC)</dt>
          <dd>
            <Timestamp date={row.deadline_at} />
          </dd>
        </div>
        <div>
          <dt>Finished (UTC)</dt>
          <dd>
            <Timestamp date={row.finished_at} />
          </dd>
        </div>
        <div>
          <dt>Execution duration</dt>
          <dd>
            <RunDuration row={row} />
          </dd>
        </div>
      </dl>
      <div className="grid gap-[21px]">
        {row.error !== null && <Payload title="Error" body={row.error} />}
        <Payload title="Input" body={row.input} />
        <Payload
          title="Output"
          body={row.output}
          absent={
            row.status === 'running'
              ? 'This run is still running.'
              : row.status === 'queued'
                ? 'This run is waiting for a Runner.'
                : 'This run has no stored output.'
          }
        />
        {row.error === null && (
          <Payload
            title="Error"
            body={row.error}
            absent="This run has no stored error."
          />
        )}
      </div>
    </>
  )
}
