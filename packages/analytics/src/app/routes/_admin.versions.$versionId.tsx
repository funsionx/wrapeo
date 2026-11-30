import { createFileRoute } from '@tanstack/react-router'
import { VersionPage } from '@/pages/version'
import { loadVersion } from '../api/catalog'

export const Route = createFileRoute('/_admin/versions/$versionId')({
  loader: ({ params }) => loadVersion({ data: params.versionId }),
  component: () => <VersionPage details={Route.useLoaderData()} />,
})
