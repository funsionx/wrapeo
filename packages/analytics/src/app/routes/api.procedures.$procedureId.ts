import { createFileRoute } from '@tanstack/react-router'
import { deleteProcedure } from '../api/procedure-access.server'

export const Route = createFileRoute('/api/procedures/$procedureId')({
  server: {
    handlers: { DELETE: ({ params }) => deleteProcedure(params.procedureId) },
  },
})
