import { createHash, createHmac, randomBytes } from 'node:crypto'
import { redirect } from '@tanstack/react-router'
import { getCookie, getRequest, setCookie } from '@tanstack/react-start/server'
import { publicOrigin, readAdmins } from './config.server.mjs'
import {
  maxPasswordBytes,
  validUsername,
  verifyPassword,
} from './password.server.mjs'

const sessionSeconds = 8 * 60 * 60
const sessionLimit = 1000
const windowMs = 60_000
const attemptsPerAccount = 6
const attemptKey = randomBytes(32)
const attemptBucketCount = 4096
const sessions = new Map<string, { username: string; expires: number }>()
const attempts = new Uint8Array(attemptBucketCount)
let attemptsReset = 0
let activeVerifications = 0
let adminConfig: Promise<Map<string, string>> | undefined

export function configuredAdmins() {
  publicOrigin()
  adminConfig ??= (readAdmins() as Promise<Map<string, string>>).catch(
    (error) => {
      adminConfig = undefined
      throw error
    },
  )
  return adminConfig
}

function cookie() {
  const secure = publicOrigin().protocol === 'https:'
  return {
    name: secure ? '__Host-wrapeo_analytics' : 'wrapeo_analytics_local',
    options: { secure, httpOnly: true, sameSite: 'strict' as const, path: '/' },
  }
}

function sessionKey(token: string) {
  return createHash('sha256').update(token).digest('hex')
}

function currentSessionKey() {
  const token = getCookie(cookie().name)
  return token && /^[A-Za-z0-9_-]{43}$/.test(token)
    ? sessionKey(token)
    : undefined
}

export function currentUser() {
  const key = currentSessionKey()
  if (!key) return null
  const session = sessions.get(key)
  if (session && session.expires > Date.now()) return session.username
  sessions.delete(key)
  return null
}

export function requireAdmin() {
  const username = currentUser()
  if (!username) throw redirect({ to: '/sign-in' })
  return username
}

export function sameOrigin() {
  return getRequest().headers.get('origin') === publicOrigin().origin
}

export async function signIn(username: string, password: string) {
  const admins = await configuredAdmins()
  if (!sameOrigin()) return 'origin'
  if (
    !validUsername.test(username) ||
    !password ||
    Buffer.byteLength(password) > maxPasswordBytes
  )
    return 'invalid'
  const now = Date.now()
  if (now >= attemptsReset) {
    attempts.fill(0)
    attemptsReset = now + windowMs
  }
  const bucket =
    createHmac('sha256', attemptKey).update(username).digest().readUInt16BE() %
    attemptBucketCount
  if (attempts[bucket] >= attemptsPerAccount || activeVerifications >= 2) {
    return 'limited'
  }
  attempts[bucket] += 1
  activeVerifications += 1
  try {
    if (!(await verifyPassword(password, admins.get(username))))
      return 'invalid'
  } finally {
    activeVerifications -= 1
  }
  for (const [key, session] of sessions) {
    if (session.expires <= now) sessions.delete(key)
  }
  const currentKey = currentSessionKey()
  if (currentKey) sessions.delete(currentKey)
  if (sessions.size >= sessionLimit) return 'limited'
  const token = randomBytes(32).toString('base64url')
  sessions.set(sessionKey(token), {
    username,
    expires: Date.now() + sessionSeconds * 1000,
  })
  const { name, options } = cookie()
  setCookie(name, token, { ...options, maxAge: sessionSeconds })
  return 'success'
}

export function signOut() {
  if (!sameOrigin()) return false
  const key = currentSessionKey()
  if (key) sessions.delete(key)
  const { name, options } = cookie()
  setCookie(name, '', { ...options, maxAge: 0 })
  return true
}
