import { createFileRoute } from '@tanstack/react-router'
import { databaseReady } from '@/entities/catalog/index.server'
import { configuredAdmins } from '@/features/admin-session/index.server'

export const Route = createFileRoute('/healthz')({
  server: {
    handlers: {
      GET: async () => {
        try {
          await configuredAdmins()
          await databaseReady()
          return new Response('ok\n')
        } catch {
          return new Response('unavailable\n', { status: 503 })
        }
      },
    },
  },
})
