import {
  makeVerifier,
  maxPasswordBytes,
  validUsername,
} from '../src/features/admin-session/provisioning.server.mjs'

try {
  const username = process.argv[2]
  if (
    process.argv.length !== 3 ||
    !validUsername.test(username) ||
    process.stdin.isTTY
  ) {
    throw new Error(
      'Pipe a password into: node scripts/hash-password.mjs <username>',
    )
  }
  const chunks = []
  let size = 0
  for await (const chunk of process.stdin) {
    size += chunk.length
    if (size > maxPasswordBytes + 2)
      throw new Error('Password input is too long.')
    chunks.push(chunk)
  }
  const password = new TextDecoder('utf-8', { fatal: true })
    .decode(Buffer.concat(chunks))
    .replace(/\r?\n$/, '')
  const verifier = await makeVerifier(password)
  console.log(JSON.stringify({ [username]: verifier }, null, 2))
} catch (error) {
  console.error(
    error instanceof Error
      ? error.message
      : 'Could not generate password verifier.',
  )
  process.exitCode = 1
}
