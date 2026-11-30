import { createRouter } from '@tanstack/react-router'
import { PendingPage } from '@/shared/ui/PendingPage'
import { routeTree } from '../routeTree.gen'
import { RecordMissing, RouteError } from './ui/RouteStates'

export function getRouter() {
  return createRouter({
    routeTree,
    parseSearch: (input) => Object.fromEntries(new URLSearchParams(input)),
    stringifySearch: (search) => {
      const params = new URLSearchParams()
      for (const [key, value] of Object.entries(search)) {
        if (
          value !== undefined &&
          value !== '' &&
          !(key === 'page' && value === 1)
        )
          params.set(key, String(value))
      }
      const encoded = params.toString()
      return encoded ? `?${encoded}` : ''
    },
    defaultErrorComponent: RouteError,
    defaultNotFoundComponent: RecordMissing,
    defaultPendingComponent: PendingPage,
    defaultPendingMs: 180,
    defaultPendingMinMs: 180,
    defaultStaleTime: 0,
    defaultGcTime: 0,
  })
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof getRouter>
  }
}
