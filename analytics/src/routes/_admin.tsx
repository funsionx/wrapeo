import { createFileRoute, Link, Outlet } from '@tanstack/react-router'
import { Activity, LayoutDashboard, ListTree, LogOut } from 'lucide-react'
import { session } from '../functions'
import { Brand } from '../ui'

export const Route = createFileRoute('/_admin')({
  beforeLoad: () => session(),
  component: AdminShell,
})

function AdminShell() {
  const { username } = Route.useRouteContext()
  return <div className="shell">
    <a className="skip-link" href="#main">Skip to content</a>
    <aside className="sidebar">
      <Brand />
      <nav className="primary-nav" aria-label="Analytics">
        <Link to="/" activeOptions={{ exact: true }} activeProps={{ 'aria-current': 'page' }}><LayoutDashboard size={17} aria-hidden />Overview</Link>
        <Link to="/procedures" activeProps={{ 'aria-current': 'page' }}><ListTree size={17} aria-hidden />Procedures</Link>
        <Link to="/runs" activeProps={{ 'aria-current': 'page' }}><Activity size={17} aria-hidden />Runs</Link>
      </nav>
      <form method="post" action="/sign-out" className="account">
        <span title={username}>{username}</span>
        <button className="icon-button" type="submit" title="Sign out" aria-label="Sign out"><LogOut size={17} aria-hidden /></button>
      </form>
    </aside>
    <main id="main" tabIndex={-1} className="main"><Outlet /></main>
  </div>
}
