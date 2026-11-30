import { Link, useRouter } from '@tanstack/react-router'
import { ArrowDownLeft, ArrowLeft, ArrowRight, ArrowUpRight, Braces, CircleAlert, Clock3, Layers3, Terminal, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import type { RunSummary } from './server/catalog.server'

export function Brand() {
  return <div className="brand">
    <div className="brand-mark"><Layers3 size={22} strokeWidth={1.75} aria-hidden /></div>
    <div>Wrapeo <strong>Analytics</strong></div>
  </div>
}

export function PageHeading({ title, children, path }: { title: string; children?: ReactNode; path?: ReactNode }) {
  return <header className="page-heading">
    {path && <nav className="breadcrumb" aria-label="Breadcrumb"><ArrowDownLeft size={15} aria-hidden />{path}</nav>}
    <h1>{title}</h1>
    {children && <p>{children}</p>}
  </header>
}

export function Empty({ title, children, icon: Icon = Terminal }: { title: string; children?: ReactNode; icon?: LucideIcon }) {
  return <div className="empty"><Icon size={22} aria-hidden /><div><strong>{title}</strong>{children && <p>{children}</p>}</div></div>
}

export function RouteError({ reset }: { reset: () => void }) {
  const router = useRouter()
  return <section className="route-state" role="alert">
    <Empty title="Analytics could not load this page" icon={CircleAlert}>Try again. If the problem persists, check the Analytics service and database connection.</Empty>
    <button className="button" onClick={() => { void router.invalidate(); reset() }}>Try again</button>
  </section>
}

export function RecordMissing() {
  return <section className="route-state">
    <Empty title="Record unavailable" icon={CircleAlert}>Check the address or find the record from Analytics.</Empty>
    <Link className="button" to="/">Go to overview</Link>
  </section>
}

export function PendingPage({ label = 'Loading records' }: { label?: string }) {
  return <div className="pending" role="status">
    <span>{label}…</span><div /><div /><div />
  </div>
}

const timestampFormat = new Intl.DateTimeFormat('en-GB', {
  dateStyle: 'medium', timeStyle: 'medium', timeZone: 'UTC',
})

const dateFormat = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeZone: 'UTC' })
const timeFormat = new Intl.DateTimeFormat('en-GB', { timeStyle: 'medium', timeZone: 'UTC' })

export function Timestamp({ date, compact = false }: { date: Date | null; compact?: boolean }) {
  if (!date) return <span className="muted">—</span>
  return <time title={date.toISOString()} dateTime={date.toISOString()}>
    {compact ? <>{dateFormat.format(date)}<span className="table-time">{timeFormat.format(date)}</span></> : timestampFormat.format(date)}
  </time>
}

export function Status({ status }: { status: RunSummary['status'] }) {
  return <span className={`status ${status}`}><span />{status}</span>
}

export function RunTable({ rows, empty }: { rows: RunSummary[]; empty: ReactNode }) {
  if (!rows.length) return empty
  return <div className="table-scroll" tabIndex={0} aria-label="Run records">
    <table aria-label="Runs" className="run-table"><thead><tr>
      <th scope="col">Procedure</th><th scope="col">Status</th><th scope="col">Started <span className="table-note">UTC</span></th><th scope="col" className="run-id">Run ID</th>
    </tr></thead><tbody>
      {rows.map((row) => <tr key={row.id}>
        <td><Link to="/runs/$runId" params={{ runId: row.id }} className="row-link">{row.slug}<ArrowUpRight size={13} aria-hidden /></Link></td>
        <td><Status status={row.status} /></td>
        <td><Timestamp date={row.started_at} compact /></td>
        <td className="muted mono run-id">{row.id}</td>
      </tr>)}
    </tbody></table>
  </div>
}

export function Pagination({ page, previous, next }: { page: number; previous?: ReactNode; next?: ReactNode }) {
  return <nav className="pagination" aria-label="Pagination">
    <span>Page {page}</span>
    <div>{previous ?? <span className="button disabled"><ArrowLeft size={15} aria-hidden /> Previous</span>}
      {next ?? <span className="button disabled">Next <ArrowRight size={15} aria-hidden /></span>}</div>
  </nav>
}

export function Payload({ title, body, kind = 'json', absent }: { title: string; body: string | null; kind?: 'json' | 'source'; absent?: string }) {
  const id = title.toLowerCase().replaceAll(' ', '-')
  return <section className="payload" aria-labelledby={id}>
    <header><h2 id={id}>{title}</h2><span className="format">{kind === 'json' ? <Braces size={14} aria-label="JSON" /> : <Terminal size={14} aria-label="Source text" />}</span></header>
    {body === null ? <p className="absent">{absent}</p> : <pre tabIndex={0} aria-label={`${title} contents`}><code>{body}</code></pre>}
  </section>
}

export function RunDuration({ row }: { row: RunSummary }) {
  if (!row.finished_at) return <span className="muted">—</span>
  const seconds = (row.finished_at.getTime() - row.started_at.getTime()) / 1000
  return <span className="duration"><Clock3 size={14} aria-hidden /> {seconds.toFixed(3)} s</span>
}
