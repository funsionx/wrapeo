import { Await, createFileRoute, Link } from '@tanstack/react-router'
import { Activity, ArrowRight, CircleAlert } from 'lucide-react'
import { loadActivity, loadOverview } from '../functions'
import { Empty, PageHeading, PendingPage, RunTable } from '../ui'

export const Route = createFileRoute('/_admin/')({
  loader: async () => {
    const activity = loadActivity().then(
      (rows) => ({ rows }),
      () => ({ rows: null }),
    )
    return { counts: await loadOverview(), activity }
  },
  component: Overview,
})

function Overview() {
  const { counts, activity } = Route.useLoaderData()
  return <>
    <PageHeading title="Overview">Inspect the procedure catalog and trace executions to their pinned versions.</PageHeading>
    <section className="overview-totals" aria-labelledby="catalog-summary">
      <h2 id="catalog-summary">Catalog</h2>
      <dl className="catalog-counts">
        <div><dt>Procedures</dt><dd>{counts.procedures}</dd></div>
        <div><dt>Published versions</dt><dd>{counts.versions}</dd></div>
      </dl>
      <Link to="/procedures" className="text-link">Browse procedures <ArrowRight size={15} aria-hidden /></Link>
    </section>
    <section className="overview-runs" aria-labelledby="activity-summary">
      <header className="section-heading"><h2 id="activity-summary"><Activity size={19} aria-hidden /> Run activity</h2><Link className="text-link" to="/runs">Browse runs <ArrowRight size={15} aria-hidden /></Link></header>
      <dl className="activity-counts">
        <div><dt>Running now</dt><dd>{counts.running}</dd></div>
        <div><dt>Started in last 24h</dt><dd>{counts.runs_24h}</dd></div>
        <div><dt>Failed or unknown in last 24h</dt><dd>{counts.attention_24h}</dd></div>
      </dl>
      <h3>Recent runs</h3>
      <Await promise={activity} fallback={<PendingPage label="Loading recent runs" />}>
        {({ rows }) => rows
          ? <RunTable rows={rows} empty={<Empty title="No runs recorded">Executions appear here after a procedure starts.</Empty>} />
          : <Empty title="Recent runs are unavailable" icon={CircleAlert}>Open Runs to try again.</Empty>}
      </Await>
    </section>
  </>
}
