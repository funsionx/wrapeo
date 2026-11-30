import { randomBytes, scrypt, timingSafeEqual } from 'node:crypto'
import { promisify } from 'node:util'

const derive = promisify(scrypt)
const options = { N: 32768, r: 8, p: 3, maxmem: 48 * 1024 * 1024 }
const digestSize = 32
export const validUsername = /^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,63}$/
export const verifierPattern = /^scrypt-v1:([a-f0-9]{32}):([a-f0-9]{64})$/
export const maxPasswordBytes = 512
const dummyVerifier = `scrypt-v1:${'0'.repeat(32)}:${'0'.repeat(64)}`

export async function makeVerifier(password) {
  const bytes = Buffer.byteLength(password)
  if (bytes < 16 || bytes > maxPasswordBytes) {
    throw new Error('Use a password between 16 and 512 UTF-8 bytes.')
  }
  const salt = randomBytes(16)
  const digest = await derive(password, salt, digestSize, options)
  return `scrypt-v1:${salt.toString('hex')}:${digest.toString('hex')}`
}

export async function verifyPassword(password, verifier) {
  if (!password || Buffer.byteLength(password) > maxPasswordBytes) return false
  const match = verifierPattern.exec(verifier ?? dummyVerifier)
  if (!match) return false
  const digest = await derive(
    password,
    Buffer.from(match[1], 'hex'),
    digestSize,
    options,
  )
  return (
    timingSafeEqual(digest, Buffer.from(match[2], 'hex')) && verifier != null
  )
}
