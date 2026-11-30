import { classHighlighter, highlightTree } from '@lezer/highlight'
import { parser as javascriptParser } from '@lezer/javascript'
import { parser as jsonParser } from '@lezer/json'

export function highlight(text: string, language: 'json' | 'javascript') {
  // Always render the complete text. Bound the number of spans a large payload can create.
  const limit = 64 * 1024
  const prefix = text.slice(0, limit)
  const parser = language === 'json' ? jsonParser : javascriptParser
  const segments: { offset: number; text: string; className?: string }[] = []
  let offset = 0

  highlightTree(
    parser.parse(prefix),
    classHighlighter,
    (from, to, className) => {
      if (offset < from)
        segments.push({ offset, text: text.slice(offset, from) })
      segments.push({ offset: from, text: text.slice(from, to), className })
      offset = to
    },
  )

  if (offset < text.length) segments.push({ offset, text: text.slice(offset) })
  return segments
}

export function formatJson(text: string) {
  try {
    JSON.parse(text)
  } catch {
    return text
  }

  // Format the original tokens so PostgreSQL's numeric values keep their precision.
  const tokens = text.match(/"(?:[^"\\]|\\.)*"|[{}[\],:]|[^\s{}[\],:]+/g) ?? []
  let level = 0
  const indent = () => `\n${'  '.repeat(Math.min(level, 16))}`

  return tokens
    .map((token, index) => {
      const next = tokens[index + 1]
      const before = tokens[index - 1]
      switch (token) {
        case '{':
        case '[':
          level += 1
          return token + (next === '}' || next === ']' ? '' : indent())
        case '}':
        case ']':
          level -= 1
          return (before === '{' || before === '[' ? '' : indent()) + token
        case ',':
          return token + indent()
        case ':':
          return ': '
        default:
          return token
      }
    })
    .join('')
}
