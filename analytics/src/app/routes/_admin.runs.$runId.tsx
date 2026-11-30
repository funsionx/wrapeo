import { createFileRoute } from '@tanstack/react-router'
import { RunPage } from '@/pages/run'
import { loadRun } from '../api/catalog'

export const Route = createFileRoute('/_admin/runs/$runId')({
  loader: ({ params }) => loadRun({ data: params.runId }),
  component: () => <RunPage row={Route.useLoaderData()} />,
})
