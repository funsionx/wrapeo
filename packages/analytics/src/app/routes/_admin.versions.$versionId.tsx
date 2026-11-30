import { createFileRoute } from '@tanstack/react-router'
import { VersionPage } from '@/pages/version'
import { loadVersion } from '../api/catalog'
import { publishCandidate } from '../api/publish-candidate.server'

export const Route = createFileRoute('/_admin/versions/$versionId')({
  server: {
    handlers: {
      POST: ({ request, params }) =>
        publishCandidate(request, params.versionId),
    },
  },
  loader: ({ params }) => loadVersion({ data: params.versionId }),
  component: () => <VersionPage details={Route.useLoaderData()} />,
})
