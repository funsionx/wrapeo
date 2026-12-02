export type CoreConnection = { origin: string; token: string }

export function coreOrigin(address: string | undefined) {
  if (!address) return null
  try {
    const url = new URL(address)
    if (
      !['http:', 'https:'].includes(url.protocol) ||
      url.username ||
      url.password ||
      url.search ||
      url.hash ||
      url.pathname !== '/'
    )
      return null
    return url.origin
  } catch {
    return null
  }
}

export function agentAdminConnection(username: string): CoreConnection | null {
  const administrators = (process.env.WRAPEO_ANALYTICS_TOKEN_ADMINS ?? '')
    .split(',')
    .map((name) => name.trim())
  if (!username || !administrators.includes(username)) return null

  const token = process.env.WRAPEO_AGENT_ADMIN_TOKEN
  const origin = coreOrigin(process.env.WRAPEO_ANALYTICS_CORE_URL)
  if (!token || /\s/.test(token) || !origin) return null
  return { origin, token }
}
