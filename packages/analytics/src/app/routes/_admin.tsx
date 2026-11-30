import { createFileRoute } from '@tanstack/react-router'
import { session } from '@/features/admin-session'
import { AdminShell } from '../ui/AdminShell'

export const Route = createFileRoute('/_admin')({
  beforeLoad: () => session(),
  component: () => <AdminShell username={Route.useRouteContext().username} />,
})
