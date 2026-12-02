import { Link, Outlet } from '@tanstack/react-router'
import {
  Activity,
  KeyRound,
  LayoutDashboard,
  ListTree,
  LogOut,
} from 'lucide-react'
import { Brand } from '@/shared/ui/Brand'

const navLink =
  'flex min-h-[42px] items-center gap-[11px] rounded-[6px] px-[.78rem] text-[.88rem] font-[615] text-muted no-underline hover:bg-nav-hover hover:text-accent-hover data-[status=active]:bg-active data-[status=active]:text-accent-hover mobile:gap-[6px] mobile:px-[.58rem]'

export function AdminShell({
  username,
  canManageAgentTokens,
}: {
  username: string
  canManageAgentTokens: boolean
}) {
  return (
    <div className="grid min-h-dvh grid-cols-[234px_minmax(0,1fr)] compact:grid-cols-[201px_minmax(0,1fr)] mobile:block">
      <a
        className="absolute top-4 left-4 z-[9] -translate-y-[250%] bg-surface px-4 py-[.65rem] focus:translate-y-0"
        href="#main"
      >
        Skip to content
      </a>
      <aside className="sticky top-0 flex h-dvh flex-col gap-[42px] border-r border-line bg-sidebar px-[17px] pt-[26px] pb-[18px] mobile:relative mobile:grid mobile:h-auto mobile:grid-cols-[minmax(0,1fr)_auto] mobile:gap-x-[9px] mobile:gap-y-[14px] mobile:border-r-0 mobile:border-b mobile:px-[16px] mobile:pt-[14px] mobile:pb-[8px]">
        <Brand />
        <nav
          className="grid gap-[4px] mobile:col-span-full mobile:row-start-2 mobile:flex mobile:flex-wrap"
          aria-label="Analytics"
        >
          <Link
            className={navLink}
            to="/"
            activeOptions={{ exact: true }}
            activeProps={{ 'aria-current': 'page' }}
          >
            <LayoutDashboard size={17} aria-hidden />
            Overview
          </Link>
          <Link
            className={navLink}
            to="/procedures"
            activeProps={{ 'aria-current': 'page' }}
          >
            <ListTree size={17} aria-hidden />
            Procedures
          </Link>
          <Link
            className={navLink}
            to="/runs"
            activeProps={{ 'aria-current': 'page' }}
          >
            <Activity size={17} aria-hidden />
            Runs
          </Link>
          {canManageAgentTokens && (
            <Link
              className={navLink}
              to="/agent-tokens"
              activeProps={{ 'aria-current': 'page' }}
            >
              <KeyRound size={17} aria-hidden />
              Agent tokens
            </Link>
          )}
        </nav>
        <form
          method="post"
          action="/sign-out"
          className="mt-auto flex items-center justify-between gap-2 border-t border-line px-1 pt-[.7rem] mobile:m-0 mobile:max-w-[7rem] mobile:border-t-0 mobile:p-0"
        >
          <span
            className="min-w-0 truncate text-[.83rem] font-[615] mobile:text-[.77rem] narrow:max-w-[5rem]"
            title={username}
          >
            {username}
          </span>
          <button
            className="grid size-[36px] cursor-pointer place-items-center rounded-[5px] border-0 bg-transparent text-muted hover:bg-active hover:text-accent-hover active:translate-y-px"
            type="submit"
            title="Sign out"
            aria-label="Sign out"
          >
            <LogOut size={17} aria-hidden />
          </button>
        </form>
      </aside>
      <main
        id="main"
        tabIndex={-1}
        className="mx-auto w-[min(100%,1310px)] min-w-0 px-[clamp(23px,5vw,73px)] pt-[56px] pb-[60px] mobile:px-[16px] mobile:pt-[28px] mobile:pb-[40px]"
      >
        <Outlet />
      </main>
    </div>
  )
}
