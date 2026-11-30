import { Readable } from 'node:stream'
import { afterEach, expect, test, vi } from 'vitest'
import {
  verifierPattern,
  verifyPassword,
} from '../src/features/admin-session/api/password.server.mjs'

vi.mock('../.output/server/index.mjs', () => ({}))

const originalStdin = Object.getOwnPropertyDescriptor(process, 'stdin')
const originalArgv = process.argv
const originalExitCode = process.exitCode

afterEach(() => {
  Object.defineProperty(process, 'stdin', originalStdin)
  process.argv = originalArgv
  process.exitCode = originalExitCode
  vi.restoreAllMocks()
  vi.unstubAllEnvs()
})

async function hash(username, chunks, isTTY = false) {
  vi.resetModules()
  process.argv = ['node', 'scripts/hash-password.mjs', username]
  const stdin = Readable.from(chunks)
  stdin.isTTY = isTTY
  Object.defineProperty(process, 'stdin', { configurable: true, value: stdin })
  const output = vi.spyOn(console, 'log').mockImplementation(() => undefined)
  const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  await import('./hash-password.mjs')
  return { output, errors }
}

test('the hash command reads UTF-8 bytes and strips one final CRLF', async () => {
  const password = 'fictional-provisioning-password'
  const { output, errors } = await hash('operator', [
    Buffer.from(password),
    Buffer.from('\r\n'),
  ])
  const parsed = JSON.parse(output.mock.calls[0][0])
  expect(parsed.operator).toMatch(verifierPattern)
  expect(await verifyPassword(password, parsed.operator)).toBe(true)
  expect(errors).not.toHaveBeenCalled()
})

test.each([
  ['operator', [Buffer.alloc(515)], false, 'Password input is too long.'],
  ['operator', [Buffer.from([0xff])], false, expect.stringMatching(/utf-8/i)],
  [
    'operator',
    [Buffer.from('short')],
    false,
    expect.stringContaining('between 16 and 512'),
  ],
  ['bad username', [], false, expect.stringContaining('Pipe a password into')],
  ['operator', [], true, expect.stringContaining('Pipe a password into')],
])(
  'the hash command rejects invalid input for %s',
  async (username, chunks, isTTY, message) => {
    const { output, errors } = await hash(username, chunks, isTTY)
    expect(output).not.toHaveBeenCalled()
    expect(errors).toHaveBeenCalledExactlyOnceWith(message)
    expect(process.exitCode).toBe(1)
  },
)

test('startup rejects missing configuration before importing Nitro', async () => {
  vi.resetModules()
  vi.stubEnv('WRAPEO_ANALYTICS_ORIGIN', undefined)
  const error = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  const exit = vi.spyOn(process, 'exit').mockImplementation(() => {
    throw new Error('exit')
  })
  await expect(import('./start.mjs')).rejects.toThrow('exit')
  expect(exit).toHaveBeenCalledWith(1)
  expect(error).toHaveBeenCalledExactlyOnceWith(
    expect.stringContaining('WRAPEO_ANALYTICS_DATABASE_URL'),
  )
})
