import { createFileRoute } from '@tanstack/react-router'
import { signOut } from '../server/auth.server'

export const Route = createFileRoute('/sign-out')({
  server: { handlers: {
    POST: () => signOut()
      ? new Response(null, { status: 303, headers: { Location: '/sign-in', 'Clear-Site-Data': '"cache", "storage"' } })
      : new Response('Forbidden\n', { status: 403 }),
  } },
})
