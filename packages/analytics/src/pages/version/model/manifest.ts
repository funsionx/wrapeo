function object(value: unknown): Record<string, unknown> | undefined {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined
}

function valueType(value: unknown): string {
  if (value === null) return 'null'
  return Array.isArray(value) ? 'array' : typeof value
}

function schemaShape(value: unknown): unknown {
  if (typeof value === 'boolean') return value
  const schema = object(value)
  if (!schema) return undefined
  const { type, properties, items, required, $ref } = schema

  const fields = object(properties)
  return {
    type:
      type ??
      (Object.hasOwn(schema, 'const') ? valueType(schema.const) : undefined),
    $ref,
    properties:
      fields &&
      Object.fromEntries(
        Object.entries(fields).map(([field, definition]) => [
          field,
          schemaShape(definition) ?? {},
        ]),
      ),
    items: Array.isArray(items) ? items.map(schemaShape) : schemaShape(items),
    required,
  }
}

export function manifestSchemas(text: string) {
  try {
    const manifest = object(JSON.parse(text))
    return {
      input: JSON.stringify(schemaShape(manifest?.input_schema), null, 2),
      output: JSON.stringify(schemaShape(manifest?.output_schema), null, 2),
    }
  } catch {
    return {}
  }
}
