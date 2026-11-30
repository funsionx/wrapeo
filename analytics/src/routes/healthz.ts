import { createFileRoute } from '@tanstack/react-router'
import { configuredAdmins } from '../server/auth.server'
import { databaseReady } from '../server/catalog.server'

export const Route = createFileRoute('/healthz')({
  server: { handlers: {
    GET: async () => {
      try {
        await configuredAdmins()
        await databaseReady()
        return new Response('ok\n')
      } catch {
        return new Response('unavailable\n', { status: 503 })
      }
    },
  } },
})
