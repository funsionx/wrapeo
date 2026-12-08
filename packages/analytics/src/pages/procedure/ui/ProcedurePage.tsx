import { Link, useRouter } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, ArrowUpRight } from 'lucide-react'
import type {
  Procedure as ProcedureRecord,
  VersionSummary,
} from '@/entities/catalog'
import { Status } from '@/entities/catalog/ui'
import {
  type AccessResult,
  type ProcedureAccess as AccessState,
  ArchiveProcedure,
} from '@/features/manage-procedure-access'
import {
  ProcedureSecretReview,
  type ProcedureSecrets,
  type SecretResult,
} from '@/features/manage-procedure-secrets'
import { Empty } from '@/shared/ui/Empty'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Pagination } from '@/shared/ui/Pagination'
import { RecordsTable } from '@/shared/ui/RecordsTable'
import {
  button,
  metadata,
  monospace,
  monospaceRowLink,
  sectionHeading,
} from '@/shared/ui/styles'
import { Timestamp } from '@/shared/ui/Timestamp'
import {
  type LoadGrants,
  type LoadTokens,
  ProcedureAccess,
} from './ProcedureAccess'

export function ProcedurePage({
  page,
  params,
  procedure,
  rows,
  hasMore,
  access,
  secrets,
  loadTokens,
  loadGrants,
  canDelete,
}: {
  page: number
  params: { procedureId: string }
  procedure: ProcedureRecord
  rows: VersionSummary[]
  hasMore: boolean
  access?: AccessResult<AccessState | null>
  secrets?: SecretResult<ProcedureSecrets>
  loadTokens: LoadTokens
  loadGrants: LoadGrants
  canDelete: boolean
}) {
  const router = useRouter()
  return (
    <>
      <PageHeading
        title={procedure.slug}
        path={<Link to="/procedures">Procedures</Link>}
        action={
          canDelete && (
            <ArchiveProcedure
              id={procedure.id}
              slug={procedure.slug}
              onArchived={() =>
                router.navigate({ to: '/procedures', replace: true })
              }
            />
          )
        }
      >
        Publication history and active version.
      </PageHeading>
      <dl className={metadata}>
        <div>
          <dt>Procedure ID</dt>
          <dd className={monospace}>{procedure.id}</dd>
        </div>
        <div>
          <dt>Active version</dt>
          <dd>
            {procedure.active_version_id ? (
              <Link
                className={monospace}
                to="/versions/$versionId"
                params={{ versionId: procedure.active_version_id }}
              >
                {procedure.active_version_id}
              </Link>
            ) : (
              'No active version'
            )}
          </dd>
        </div>
      </dl>
      <ProcedureAccess
        key={procedure.id}
        procedure={procedure}
        rows={rows}
        result={access}
        loadTokens={loadTokens}
        loadGrants={loadGrants}
      />
      {secrets && (
        <ProcedureSecretReview slug={procedure.slug} result={secrets} />
      )}
      <section aria-labelledby="version-history">
        <header className={sectionHeading}>
          <h2 id="version-history">Version history</h2>
        </header>
        {rows.length ? (
          <RecordsTable
            label="Version history"
            scrollLabel="Scrollable records"
          >
            <thead>
              <tr>
                <th scope="col">Version ID</th>
                <th scope="col">State</th>
                <th scope="col">
                  Published{' '}
                  <span className="ml-[.15rem] text-[.68rem] font-[650] text-muted">
                    UTC
                  </span>
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.id}>
                  <td>
                    <Link
                      className={monospaceRowLink}
                      to="/versions/$versionId"
                      params={{ versionId: row.id }}
                    >
                      {row.id}
                      <ArrowUpRight size={13} aria-hidden />
                    </Link>
                  </td>
                  <td>
                    {row.is_active ? (
                      <Status status="succeeded">Active</Status>
                    ) : (
                      <span className="text-muted">Inactive</span>
                    )}
                  </td>
                  <td>
                    <Timestamp date={row.created_at} />
                  </td>
                </tr>
              ))}
            </tbody>
          </RecordsTable>
        ) : (
          <Empty
            title={
              page > 1 ? 'No versions on this page' : 'No versions published'
            }
          />
        )}
        <Pagination
          page={page}
          previous={
            (page > 1 && (
              <Link
                className={button}
                to="/procedures/$procedureId"
                params={params}
                search={{ page: page - 1 }}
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
                to="/procedures/$procedureId"
                params={params}
                search={{ page: page + 1 }}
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
