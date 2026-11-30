import { redirect } from '@tanstack/react-router'
import { createServerFn } from '@tanstack/react-start'
import { currentUser, requireAdmin } from './auth.server'

export const session = createServerFn().handler(async () => ({
  username: requireAdmin(),
}))

export const guest = createServerFn().handler(async () => {
  if (currentUser()) throw redirect({ to: '/' })
})
