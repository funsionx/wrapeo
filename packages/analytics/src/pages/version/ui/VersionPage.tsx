import { Link } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import type { Version as VersionRecord } from '@/entities/catalog'
import { Status } from '@/entities/catalog/ui'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Payload } from '@/shared/ui/Payload'
import { metadata, monospace, textLink } from '@/shared/ui/styles'
import { Timestamp } from '@/shared/ui/Timestamp'

export function VersionPage({ row }: { row: VersionRecord }) {
  return (
    <>
      <PageHeading
        title={row.slug}
        path={
          <Link
            to="/procedures/$procedureId"
            params={{ procedureId: row.procedure_id }}
          >
            Procedure history
          </Link>
        }
      >
        Published version
      </PageHeading>
      <dl className={metadata}>
        <div>
          <dt>Version ID</dt>
          <dd className={monospace}>{row.id}</dd>
        </div>
        <div>
          <dt>State</dt>
          <dd>
            {row.is_active ? (
              <Status status="succeeded">Active</Status>
            ) : (
              'Inactive'
            )}
          </dd>
        </div>
        <div>
          <dt>Published (UTC)</dt>
          <dd>
            <Timestamp date={row.created_at} />
          </dd>
        </div>
        <div>
          <dt>Parent version ID</dt>
          <dd>
            {row.parent_version_id ? (
              <Link
                className={monospace}
                to="/versions/$versionId"
                params={{ versionId: row.parent_version_id }}
              >
                {row.parent_version_id}
              </Link>
            ) : (
              'First version'
            )}
          </dd>
        </div>
        <div>
          <dt>Content digest</dt>
          <dd className={monospace}>{row.content_digest}</dd>
        </div>
        <div>
          <dt>Executions</dt>
          <dd>
            <Link className={textLink} to="/runs" search={{ q: row.id }}>
              View runs <ArrowRight size={15} aria-hidden />
            </Link>
          </dd>
        </div>
      </dl>
      <div className="grid gap-[21px]">
        <Payload title="Manifest" body={row.manifest} />
        <Payload title="Source" body={row.source} kind="source" />
      </div>
    </>
  )
}
