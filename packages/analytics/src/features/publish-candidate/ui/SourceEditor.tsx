import { javascript } from '@codemirror/lang-javascript'
import { Compartment, EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { basicSetup } from 'codemirror'
import { useEffect, useRef } from 'react'

const theme = EditorView.theme({
  '&': { minWidth: '0', maxWidth: '100%', fontSize: '.84rem' },
  '.cm-scroller': {
    minHeight: '12rem',
    maxHeight: '28rem',
    overflow: 'auto',
    fontFamily: 'var(--font-mono)',
    lineHeight: '1.65',
  },
  '.cm-content': { paddingBlock: '.85rem' },
  '.cm-line': { paddingInline: '.7rem' },
  '.cm-gutters': {
    borderRight: '1px solid var(--color-line)',
    color: 'var(--color-muted)',
    backgroundColor: 'var(--color-table-head)',
  },
  '&.cm-focused': {
    outline: '2px solid var(--color-focus)',
    outlineOffset: '-2px',
  },
})

const editable = new Compartment()

function editability(disabled: boolean) {
  return [EditorView.editable.of(!disabled), EditorState.readOnly.of(disabled)]
}

export default function SourceEditor({
  source,
  disabled,
  onChange,
}: {
  source: string
  disabled: boolean
  onChange: (source: string) => void
}) {
  const container = useRef<HTMLDivElement>(null)
  const editor = useRef<EditorView | null>(null)

  useEffect(() => {
    const view = new EditorView({
      parent: container.current ?? undefined,
      state: EditorState.create({
        doc: source,
        extensions: [
          basicSetup,
          javascript(),
          ...(source.includes('\r\n') &&
          !source.replaceAll('\r\n', '').includes('\n')
            ? [EditorState.lineSeparator.of('\r\n')]
            : []),
          theme,
          editable.of(editability(false)),
          EditorView.contentAttributes.of({
            'aria-label': 'JavaScript source editor',
          }),
          EditorView.updateListener.of((update) => {
            if (update.docChanged) onChange(update.state.sliceDoc())
          }),
        ],
      }),
    })
    editor.current = view
    view.focus()
    return () => {
      editor.current = null
      view.destroy()
    }
  }, [source, onChange])

  useEffect(() => {
    editor.current?.dispatch({
      effects: editable.reconfigure(editability(disabled)),
    })
  }, [disabled])

  return <div ref={container} className="min-w-0" />
}
