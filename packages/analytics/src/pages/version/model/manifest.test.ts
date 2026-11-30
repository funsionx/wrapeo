import { expect, test } from 'vitest'
import { manifestSchemas } from './manifest'

test('projects nested schema fields and types without rendering instance values', () => {
  const shape = manifestSchemas(
    JSON.stringify({
      input_schema: {
        type: 'object',
        properties: {
          plan: { const: 'do not render this value' },
          events: {
            type: 'array',
            items: [{ type: 'number' }, { $ref: '#/$defs/event' }],
          },
          expected: true,
          wrong: null,
        },
        required: ['events'],
      },
      output_schema: false,
    }),
  )
  expect(JSON.parse(shape.input ?? '')).toEqual({
    type: 'object',
    properties: {
      plan: { type: 'string' },
      events: {
        type: 'array',
        items: [{ type: 'number' }, { $ref: '#/$defs/event' }],
      },
      expected: true,
      wrong: {},
    },
    required: ['events'],
  })
  expect(shape.output).toBe('false')
  expect(manifestSchemas('legacy invalid manifest')).toEqual({})
})
