import assert from 'node:assert/strict'
import { test } from 'vitest'
import {
  normalizePage,
  normalizeProcedureSearch,
  normalizeRunSearch,
  pageSearch,
  procedureSearch,
  recordId,
  runSearch,
} from './search'

test('normalizes bounded catalog search and strips SQL-incompatible control characters', () => {
  assert.deepEqual(
    normalizeProcedureSearch({ q: '\x00  42\xdf\n ', page: '0002' }),
    { q: '42ß', page: 2 },
  )
  assert.deepEqual(
    normalizeProcedureSearch({ q: 'x'.repeat(101), page: 1001 }),
    { q: 'x'.repeat(100), page: 1 },
  )
})

test('validates status and UTC date filters without normalizing invalid dates', () => {
  assert.deepEqual(
    normalizeRunSearch({
      from: '2024-02-29',
      to: '2025-02-29',
      status: 'error',
    }),
    { page: 1, q: '', status: '', from: '2024-02-29', to: '', version: '' },
  )
  assert.deepEqual(
    normalizeRunSearch({
      from: '2026-01-10',
      to: '2026-11-30',
      status: 'failed',
    }),
    {
      page: 1,
      q: '',
      status: 'failed',
      from: '2026-01-10',
      to: '2026-11-30',
      version: '',
    },
  )
})

test('bounds pagination, UUIDs, and filter inputs at the route and API boundaries', () => {
  assert.deepEqual(normalizePage(), { page: 1 })
  for (const page of [-1, 0, 2.5, Infinity, '1e2', '00002', ' ', null, true]) {
    assert.deepEqual(normalizePage({ page }), { page: 1 })
  }
  assert.deepEqual(
    pageSearch({ __TSearchSchemaInput__: 'TSearchSchemaInput', page: 1000 }),
    {
      page: 1000,
    },
  )
  assert.deepEqual(
    procedureSearch({
      __TSearchSchemaInput__: 'TSearchSchemaInput',
      q: ' 001 ',
    }),
    { page: 1, q: '001' },
  )
  assert.deepEqual(
    runSearch({
      __TSearchSchemaInput__: 'TSearchSchemaInput',
      status: 'unknown',
      from: '0099-01-01',
      to: '2026-13-01',
    }),
    {
      page: 1,
      q: '',
      status: 'unknown',
      from: '',
      to: '',
      version: '',
    },
  )
  const id = 'AC000000-0000-0000-0000-000000000000'
  assert.equal(recordId(id), id)
  assert.equal(recordId(` ${id}`), null)
  assert.equal(recordId(3), null)
})
