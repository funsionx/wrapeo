import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterEach, expect, test, vi } from 'vitest'
import { publicOrigin, readAdmins } from './config.server.mjs'

const verifier = `scrypt-v1:${'0'.repeat(32)}:${'0'.repeat(64)}`

afterEach(() => vi.unstubAllEnvs())

test.each([
  'https://analytics.example.test',
  'http://localhost:3000',
  'http://127.0.0.1:3000',
  'http://[::1]:3000',
])('accepts canonical HTTPS or loopback origins (%s)', (origin) => {
  vi.stubEnv('WRAPEO_ANALYTICS_ORIGIN', origin)
  expect(publicOrigin().origin).toBe(origin)
})

test.each([
  '',
  'https://analytics.example.test/',
  'https://user:password@example.test',
  'http://analytics.example.test',
])('rejects invalid or insecure origins (%s)', (origin) => {
  vi.stubEnv('WRAPEO_ANALYTICS_ORIGIN', origin)
  expect(() => publicOrigin()).toThrow(
    'Analytics authentication is unavailable.',
  )
})

test('loads only bounded administrator maps with valid usernames and versioned verifiers', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'wrapeo-analytics-config-'))
  const file = join(dir, 'admins.json')
  try {
    vi.stubEnv('WRAPEO_ANALYTICS_ADMINS_FILE', file)
    await expect(readAdmins()).rejects.toThrow(
      'Analytics authentication is unavailable.',
    )
    for (const value of [
      null,
      true,
      [],
      {},
      { 'bad user': verifier },
      { operator: 42 },
      { operator: 'invalid' },
      Object.fromEntries(
        Array.from({ length: 101 }, (_, index) => [`user-${index}`, verifier]),
      ),
    ]) {
      await writeFile(file, JSON.stringify(value))
      await expect(readAdmins()).rejects.toThrow(
        'Analytics authentication is unavailable.',
      )
    }
    await writeFile(file, 'x'.repeat(32769))
    await expect(readAdmins()).rejects.toThrow(
      'Analytics authentication is unavailable.',
    )
    await writeFile(file, JSON.stringify({ operator: verifier }))
    expect(await readAdmins()).toEqual(new Map([['operator', verifier]]))
    vi.stubEnv('WRAPEO_ANALYTICS_ADMINS_FILE', dir)
    await expect(readAdmins()).rejects.toThrow(
      'Analytics authentication is unavailable.',
    )
  } finally {
    await rm(dir, { recursive: true, force: true })
  }
})
