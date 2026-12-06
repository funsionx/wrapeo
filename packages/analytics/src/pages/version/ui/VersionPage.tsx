import { Link } from '@tanstack/react-router'
import { ArrowRight, ArrowUpRight, ChevronDown } from 'lucide-react'
import type { VersionInspection } from '@/entities/catalog'
import { RunDuration, Status } from '@/entities/catalog/ui'
import {
  ProcedureSecretReview,
  type ProcedureSecrets,
  type SecretResult,
} from '@/features/manage-procedure-secrets'
import { formatJson } from '@/shared/lib/code'
import { CodeBlock } from '@/shared/ui/CodeBlock'
import { Empty } from '@/shared/ui/Empty'
import { PageHeading } from '@/shared/ui/PageHeading'
import {
  metadata,
  monospace,
  sectionHeading,
  textLink,
} from '@/shared/ui/styles'
import { Timestamp } from '@/shared/ui/Timestamp'
import { VersionFlow } from './VersionFlow'
import { VersionSource } from './VersionSource'

const summaryStyle =
  'flex cursor-pointer items-center justify-between gap-3 py-3 text-[.95rem] font-[650] [&>svg]:group-open:rotate-180'

export function VersionPage({
  details,
}: {
  details: VersionInspection & {
    canPublish: boolean
    secrets?: SecretResult<ProcedureSecrets>
  }
}) {
  const { version, recentRuns, example, canPublish, secrets } = details

  return (
    <>
      <PageHeading
        title={version.slug}
        path={
          <Link
            to="/procedures/$procedureId"
            params={{ procedureId: version.procedure_id }}
          >
            Procedure history
          </Link>
        }
      />
      <dl className="mb-[30px] grid grid-cols-2 items-start gap-3 border-y border-line py-3 narrow:grid-cols-[minmax(0,1fr)_auto] [&_dt]:text-[.78rem] [&_dt]:font-[580] [&_dt]:text-muted [&_dd]:mt-[.2rem] [&_dd]:wrap-anywhere">
        <div>
          <dt>Published</dt>
          <dd>
            <Timestamp date={version.created_at} />{' '}
            <span className="text-[.74rem] text-muted">UTC</span>
          </dd>
        </div>
        <div>
          <dt>Status</dt>
          <dd>
            {version.is_active ? (
              <Status status="succeeded">Active</Status>
            ) : (
              <span className="text-muted">Inactive</span>
            )}
          </dd>
        </div>
      </dl>

      {secrets && (
        <ProcedureSecretReview slug={version.slug} result={secrets} />
      )}
      <section aria-labelledby="version-runs">
        <header className={sectionHeading}>
          <h2 id="version-runs">Last 3 runs</h2>
          <Link
            className={textLink}
            to="/runs"
            search={{ version: version.id }}
          >
            View all runs <ArrowRight size={15} aria-hidden />
          </Link>
        </header>
        {recentRuns.length ? (
          <ul className="m-0 list-none divide-y divide-line rounded-[8px] border border-line bg-surface p-0">
            {recentRuns.map((run) => (
              <li
                key={run.id}
                className="grid grid-cols-[minmax(0,1fr)_8rem_6rem_auto] items-center gap-x-3 gap-y-1 px-4 py-2 text-[.86rem] mobile:grid-cols-[minmax(0,1fr)_auto] mobile:py-3"
              >
                <div className="mobile:order-1">
                  <Timestamp date={run.queued_at ?? run.started_at} />{' '}
                  <span className="text-[.7rem] text-muted">UTC</span>
                </div>
                <div className="mobile:order-2 mobile:justify-self-end">
                  <Status status={run.status} />
                </div>
                <div className="text-muted mobile:order-3">
                  <RunDuration row={run} />
                </div>
                <Link
                  className={`${textLink} justify-self-end mobile:order-4`}
                  aria-label={`Open run ${run.id}`}
                  to="/runs/$runId"
                  params={{ runId: run.id }}
                >
                  Open run <ArrowUpRight size={13} aria-hidden />
                </Link>
              </li>
            ))}
          </ul>
        ) : (
          <Empty title="No runs recorded for this version" />
        )}
      </section>

      <VersionSource
        key={version.id}
        parent={version.id}
        source={version.source}
        canPublish={canPublish}
      />
      <VersionFlow manifest={version.manifest} example={example} />

      <div className="mt-8 divide-y divide-line border-y border-line">
        <details className="group">
          <summary className={summaryStyle}>
            Version details <ChevronDown size={16} aria-hidden />
          </summary>
          <dl className={metadata}>
            <div>
              <dt>Version ID</dt>
              <dd className={monospace}>{version.id}</dd>
            </div>
            <div>
              <dt>Parent version ID</dt>
              <dd>
                {version.parent_version_id ? (
                  <Link
                    className={monospace}
                    to="/versions/$versionId"
                    params={{ versionId: version.parent_version_id }}
                  >
                    {version.parent_version_id}
                  </Link>
                ) : (
                  'First version'
                )}
              </dd>
            </div>
            <div>
              <dt>Content digest</dt>
              <dd className={monospace}>{version.content_digest}</dd>
            </div>
          </dl>
        </details>
        <details className="group">
          <summary className={summaryStyle}>
            View raw manifest <ChevronDown size={16} aria-hidden />
          </summary>
          <div className="mb-3 overflow-hidden rounded-[8px] border border-line bg-surface">
            <CodeBlock
              label="Raw manifest"
              language="json"
              text={formatJson(version.manifest)}
            />
          </div>
        </details>
      </div>
    </>
  )
}
