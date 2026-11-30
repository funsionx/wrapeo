import { readFile, stat } from 'node:fs/promises'
import { validUsername, verifierPattern } from './password.server.mjs'

export function publicOrigin() {
  try {
    const value = process.env.WRAPEO_ANALYTICS_ORIGIN
    const url = new URL(value ?? '')
    if (
      value === url.origin &&
      (url.protocol === 'https:' ||
        (url.protocol === 'http:' &&
          ['localhost', '127.0.0.1', '[::1]'].includes(url.hostname)))
    ) {
      return url
    }
  } catch {
    // Configuration details are never returned to the caller.
  }
  throw new Error('Analytics authentication is unavailable.')
}

export async function readAdmins() {
  try {
    const path = process.env.WRAPEO_ANALYTICS_ADMINS_FILE ?? ''
    const info = await stat(path)
    if (!info.isFile() || info.size > 32 * 1024) throw new Error()
    const parsed = JSON.parse(await readFile(path, 'utf8'))
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
      throw new Error()
    const entries = Object.entries(parsed)
    if (
      !entries.length ||
      entries.length > 100 ||
      entries.some(
        ([name, hash]) =>
          !validUsername.test(name) ||
          typeof hash !== 'string' ||
          !verifierPattern.test(hash),
      )
    ) {
      throw new Error()
    }
    return new Map(entries)
  } catch {
    throw new Error('Analytics authentication is unavailable.')
  }
}
