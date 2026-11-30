import { expect, test } from 'vitest'
import { formatJson, highlight } from './code'

test('formats JSON without changing numeric tokens or escaped text', () => {
  const label = JSON.stringify(
    'Text with brackets { }, a newline\n and "quotes"',
  )
  const raw = `{"label":${label},"count":9007199254740993,"delta":-1.10e+17,"empty":{},"list":[[],false,null]}`
  expect(formatJson(raw)).toBe(
    [
      '{',
      `  "label": ${label},`,
      '  "count": 9007199254740993,',
      '  "delta": -1.10e+17,',
      '  "empty": {},',
      '  "list": [',
      '    [],',
      '    false,',
      '    null',
      '  ]',
      '}',
    ].join('\n'),
  )
  expect(formatJson('not json')).toBe('not json')
})

test('highlights JSON and JavaScript while preserving text, including an unstyled overflow', () => {
  const js = 'export const value = "example"\n'.repeat(2400)
  const jsSegments = highlight(js, 'javascript')
  expect(jsSegments.some((token) => token.className === 'tok-keyword')).toBe(
    true,
  )
  expect(jsSegments.map((token) => token.text).join('')).toBe(js)
  expect(jsSegments.at(-1)?.className).toBeUndefined()
  const json = '{"count":9007199254740993}'
  const jsonSegments = highlight(json, 'json')
  expect(
    jsonSegments.find((token) => token.className === 'tok-number')?.text,
  ).toBe('9007199254740993')
  expect(jsonSegments.map((token) => token.text).join('')).toBe(json)
})
