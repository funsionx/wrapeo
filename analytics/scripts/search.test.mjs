import assert from 'node:assert/strict'
import test from 'node:test'
import { normalizeProcedureSearch, normalizeRunSearch } from '../src/search.ts'

test('normalizes bounded catalog search and strips SQL-incompatible control characters', () => {
  assert.deepEqual(normalizeProcedureSearch({ q: '\x00  42\xdf\n ', page: '0002' }), { q: '42ß', page: 2 })
  assert.deepEqual(normalizeProcedureSearch({ q: 'x'.repeat(101), page: 1001 }), { q: 'x'.repeat(100), page: 1 })
})

test('validates status and UTC date filters without normalizing invalid dates', () => {
  assert.deepEqual(normalizeRunSearch({ from: '2024-02-29', to: '2025-02-29', status: 'error' }),
    { page: 1, q: '', status: '', from: '2024-02-29', to: '' })
  assert.deepEqual(normalizeRunSearch({ from: '2026-01-10', to: '2026-11-30', status: 'failed' }),
    { page: 1, q: '', status: 'failed', from: '2026-01-10', to: '2026-11-30' })
})
