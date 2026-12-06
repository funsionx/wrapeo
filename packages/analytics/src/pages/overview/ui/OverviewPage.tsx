import { Await, Link } from '@tanstack/react-router'
import { Activity, ArrowRight, CircleAlert } from 'lucide-react'
import type { CatalogCounts, RunSummary } from '@/entities/catalog'
import { Empty } from '@/shared/ui/Empty'
import { PageHeading } from '@/shared/ui/PageHeading'
import { PendingPage } from '@/shared/ui/PendingPage'
import { sectionHeading, textLink } from '@/shared/ui/styles'
import { RunTable } from '@/widgets/run-table'

const countGroup = 'flex flex-col-reverse gap-1'
const countLabel = 'text-[.81rem] font-[550] text-muted'
const countValue = 'leading-[1.15] font-[635] tracking-[-.034em] tabular-nums'

export function OverviewPage({
  counts,
  activity,
}: {
  counts: CatalogCounts
  activity: Promise<{ rows: RunSummary[] | null }>
}) {
  return (
    <>
      <PageHeading title="Overview">
        Inspect the procedure catalog and trace executions to their pinned
        versions.
      </PageHeading>
      <section
        className="grid grid-cols-[minmax(7rem,1fr)_minmax(18rem,2fr)_auto] items-center gap-5 rounded-[9px] border border-catalog-line bg-catalog px-[26px] py-[22px] compact:grid-cols-[minmax(5rem,.7fr)_minmax(12rem,1.3fr)] narrow:grid-cols-[minmax(0,1fr)] narrow:gap-3 narrow:p-[16px]"
        aria-labelledby="catalog-summary"
      >
        <h2 id="catalog-summary">Catalog</h2>
        <dl className="grid grid-cols-2 items-start">
          <div
            className={`${countGroup} border-l border-catalog-divider pl-[1.3rem] narrow:border-l-0 narrow:pl-0`}
          >
            <dt className={countLabel}>Procedures</dt>
            <dd className={`${countValue} text-[1.95rem]`}>
              {counts.procedures}
            </dd>
          </div>
          <div
            className={`${countGroup} border-l border-catalog-divider pl-[1.3rem] narrow:border-l-0 narrow:pl-0`}
          >
            <dt className={countLabel}>Published versions</dt>
            <dd className={`${countValue} text-[1.95rem]`}>
              {counts.versions}
            </dd>
          </div>
        </dl>
        <Link
          to="/procedures"
          className={`${textLink} compact:col-start-2 narrow:col-start-1 narrow:justify-self-start`}
        >
          Browse procedures <ArrowRight size={15} aria-hidden />
        </Link>
      </section>
      <section
        className="mt-[42px] mobile:mt-[32px]"
        aria-labelledby="activity-summary"
      >
        <header className={sectionHeading}>
          <h2 id="activity-summary">
            <Activity size={19} aria-hidden /> Run activity
          </h2>
          <Link className={textLink} to="/runs">
            Browse runs <ArrowRight size={15} aria-hidden />
          </Link>
        </header>
        <dl className="mb-[27px] grid grid-cols-4 items-start gap-4 narrow:grid-cols-2 border-y border-line pt-[16px] pb-[20px] narrow:gap-[.35rem]">
          <div className={countGroup}>
            <dt className={`${countLabel} narrow:text-[.75rem]`}>Queued</dt>
            <dd className={`${countValue} text-[1.6rem]`}>
              <Link to="/runs" search={{ status: 'queued' }}>
                {counts.queued}
              </Link>
            </dd>
          </div>
          <div className={countGroup}>
            <dt className={`${countLabel} narrow:text-[.75rem]`}>
              Running now
            </dt>
            <dd className={`${countValue} text-[1.6rem]`}>{counts.running}</dd>
          </div>
          <div className={countGroup}>
            <dt className={`${countLabel} narrow:text-[.75rem]`}>
              Started in last 24h
            </dt>
            <dd className={`${countValue} text-[1.6rem]`}>{counts.runs_24h}</dd>
          </div>
          <div className={countGroup}>
            <dt className={`${countLabel} narrow:text-[.75rem]`}>
              Failed or unknown in last 24h
            </dt>
            <dd className={`${countValue} text-[1.6rem]`}>
              {counts.attention_24h}
            </dd>
          </div>
        </dl>
        <h3>Recent runs</h3>
        <Await
          promise={activity}
          fallback={<PendingPage label="Loading recent runs" />}
        >
          {({ rows }) =>
            rows ? (
              <RunTable
                rows={rows}
                empty={
                  <Empty title="No runs recorded">
                    Executions appear here when submitted.
                  </Empty>
                }
              />
            ) : (
              <Empty title="Recent runs are unavailable" icon={CircleAlert}>
                Open Runs to try again.
              </Empty>
            )
          }
        </Await>
      </section>
    </>
  )
}
