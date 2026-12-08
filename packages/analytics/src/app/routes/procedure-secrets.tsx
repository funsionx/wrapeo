import { createFileRoute, type SearchSchemaInput } from '@tanstack/react-router'
import {
  procedureSlug,
  setupVersion,
} from '@/features/manage-procedure-secrets'
import { ProcedureSecretsPage, setupNotice } from '@/pages/procedure-secrets'
import { loadSecretSetup } from '../api/procedure-secrets'
import { mutateSecretSetup } from '../api/procedure-secrets.server'

export const Route = createFileRoute('/procedure-secrets')({
  validateSearch: (
    search: {
      slug?: string
      version?: string
      notice?: string
    } & SearchSchemaInput,
  ) => ({
    slug: procedureSlug(search.slug) ?? '',
    version: setupVersion(search.version),
    notice: setupNotice(search.notice),
  }),
  loaderDeps: ({ search }) => ({ slug: search.slug, version: search.version }),
  loader: ({ deps }) => loadSecretSetup({ data: deps }),
  server: { handlers: { POST: ({ request }) => mutateSecretSetup(request) } },
  component: Setup,
})

function Setup() {
  const search = Route.useSearch()
  return <ProcedureSecretsPage {...search} state={Route.useLoaderData()} />
}
