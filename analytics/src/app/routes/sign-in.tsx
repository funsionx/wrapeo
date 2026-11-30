import { createFileRoute, type SearchSchemaInput } from '@tanstack/react-router'
import { guest } from '@/features/admin-session'
import { signInResponse } from '@/features/admin-session/index.server'
import { SignInPage } from '@/pages/sign-in'

export const Route = createFileRoute('/sign-in')({
  validateSearch: (
    search: {
      notice?: 'limited' | 'invalid' | 'unavailable'
    } & SearchSchemaInput,
  ) => ({
    notice:
      search.notice === 'limited' ||
      search.notice === 'invalid' ||
      search.notice === 'unavailable'
        ? search.notice
        : undefined,
  }),
  beforeLoad: () => guest(),
  server: { handlers: { POST: ({ request }) => signInResponse(request) } },
  component: () => <SignInPage notice={Route.useSearch().notice} />,
})
