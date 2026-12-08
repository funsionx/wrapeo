import { createFileRoute } from '@tanstack/react-router'
import { manageSecretAdministration } from '../api/procedure-secrets.server'

export const Route = createFileRoute('/api/secret-administration')({
  server: {
    handlers: { POST: ({ request }) => manageSecretAdministration(request) },
  },
})
