import { createFileRoute } from '@tanstack/react-router'
import { signOutResponse } from '@/features/admin-session/index.server'

export const Route = createFileRoute('/sign-out')({
  server: { handlers: { POST: signOutResponse } },
})
