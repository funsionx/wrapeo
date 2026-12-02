import { createFileRoute } from '@tanstack/react-router'
import { session } from '@/features/admin-session'
import { AdminShell } from '../ui/AdminShell'

export const Route = createFileRoute('/_admin')({
  beforeLoad: () => session(),
  component: AdminLayout,
})

function AdminLayout() {
  const { username, canManageAgentTokens } = Route.useRouteContext()
  return (
    <AdminShell
      username={username}
      canManageAgentTokens={canManageAgentTokens}
    />
  )
}
