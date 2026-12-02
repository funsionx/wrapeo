import { redirect } from '@tanstack/react-router'
import { createServerFn } from '@tanstack/react-start'
import { getRequest } from '@tanstack/react-start/server'
import { agentAdminConnection } from '@/shared/config/core.server'
import { currentUser, requireAdmin } from './auth.server'
import { publicOrigin } from './config.server.mjs'

export const session = createServerFn().handler(async () => {
  const username = requireAdmin()
  return {
    username,
    canManageAgentTokens: Boolean(agentAdminConnection(username)),
  }
})

export const guest = createServerFn().handler(async () => {
  const origin = publicOrigin()
  const request = new URL(getRequest().url)
  if (
    origin.protocol === 'http:' &&
    request.protocol === 'http:' &&
    request.port === origin.port &&
    request.hostname !== origin.hostname &&
    ['localhost', '127.0.0.1', '[::1]'].includes(request.hostname)
  ) {
    throw redirect({
      href: new URL('/sign-in', origin).href,
      headers: { 'Cache-Control': 'no-store' },
    })
  }
  if (currentUser()) throw redirect({ to: '/' })
})
