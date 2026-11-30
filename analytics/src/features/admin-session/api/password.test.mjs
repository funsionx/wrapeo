import assert from 'node:assert/strict'
import { test } from 'vitest'
import {
  makeVerifier,
  verifierPattern,
  verifyPassword,
} from './password.server.mjs'

test('salted verifiers validate only their password', async () => {
  const password = 'fictional-test-password'
  const verifier = await makeVerifier(password)
  assert.match(verifier, verifierPattern)
  assert.notEqual(verifier, await makeVerifier(password))
  assert.equal(await verifyPassword(password, verifier), true)
  assert.equal(await verifyPassword('incorrect-password', verifier), false)
  assert.equal(await verifyPassword(password, undefined), false)
  assert.equal(await verifyPassword(password, 'invalid'), false)
})

test('rejects passwords outside the provisioning bounds', async () => {
  assert.equal(await verifyPassword(''), false)
  assert.equal(await verifyPassword('🐈'.repeat(129)), false)
  await assert.rejects(makeVerifier('short'))
  await assert.rejects(makeVerifier('🐈'.repeat(129)))
})
