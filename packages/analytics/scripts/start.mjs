import {
  publicOrigin,
  readAdmins,
} from '../src/features/admin-session/provisioning.server.mjs'

try {
  publicOrigin()
  await readAdmins()
  const url = new URL(process.env.WRAPEO_ANALYTICS_DATABASE_URL ?? '')
  if (
    !['postgres:', 'postgresql:'].includes(url.protocol) ||
    !url.hostname ||
    !url.pathname.slice(1)
  )
    throw new Error()
} catch {
  console.error(
    'Analytics startup failed. Configure WRAPEO_ANALYTICS_ORIGIN, WRAPEO_ANALYTICS_ADMINS_FILE, and WRAPEO_ANALYTICS_DATABASE_URL.',
  )
  process.exit(1)
}

await import('../.output/server/index.mjs')
