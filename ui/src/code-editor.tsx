import { useEffect, useLayoutEffect, useRef } from "react"
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands"
import { yaml } from "@codemirror/lang-yaml"
import { syntaxHighlighting } from "@codemirror/language"
import { setDiagnostics } from "@codemirror/lint"
import { unifiedMergeView } from "@codemirror/merge"
import { EditorState } from "@codemirror/state"
import { EditorView, keymap, lineNumbers } from "@codemirror/view"
import { colors, theme } from "./code-theme"

export type Problem = { line: number; message: string; warning?: boolean }

// The library underlines problems with images in the style sheet, which the
// page's security policy refuses.
const looks = EditorView.theme({
  "&": { fontSize: "13px" },
  "&.cm-focused": { outline: "none" },
  ".cm-content": { padding: "8px 0", caretColor: "var(--foreground)" },
  ".cm-line": { padding: "0 8px" },
  ".cm-gutters": { backgroundColor: "transparent", color: "var(--muted-foreground)", border: "none" },
  ".cm-lintRange-error, .cm-lintRange-warning": { backgroundImage: "none", textDecoration: "underline wavy var(--destructive)", textUnderlineOffset: "3px" },
  ".cm-lintRange-warning": { textDecorationColor: "var(--warning)" },
  ".cm-tooltip": { backgroundColor: "var(--background)", color: "var(--foreground)", border: "1px solid var(--border)", borderRadius: "6px" },
  ".cm-changedLine, .cm-insertedLine": { backgroundColor: "color-mix(in srgb, var(--primary) 12%, transparent)" },
  ".cm-deletedChunk": { backgroundColor: "color-mix(in srgb, var(--destructive) 12%, transparent)", padding: "0 8px" },
  ".cm-collapsedLines": { background: "var(--muted)", color: "var(--muted-foreground)" },
})
const common = [yaml(), looks, theme, syntaxHighlighting(colors), EditorView.lineWrapping, lineNumbers()]

// The editor adds its styles to a shadow root, as in JsonView.
const rootOf = (host: HTMLElement) => host.shadowRoot ?? host.attachShadow({ mode: "open" })

export function CodeEditor({ label, describedBy, text, problems, line, onChange }: {
  label: string; describedBy: string; text: string; problems: Problem[]
  // line is where to put the cursor. Each new object moves it again.
  line?: { number: number }; onChange: (text: string) => void
}) {
  const host = useRef<HTMLDivElement>(null)
  const editor = useRef<EditorView>(null)
  const change = useRef(onChange)
  useEffect(() => void (change.current = onChange), [onChange])
  useLayoutEffect(() => {
    const root = rootOf(host.current!)
    const view = new EditorView({
      parent: root, root,
      state: EditorState.create({
        doc: text,
        extensions: [
          common, history(), keymap.of([...defaultKeymap, ...historyKeymap, indentWithTab]),
          EditorView.contentAttributes.of({ "aria-label": label }),
          EditorView.updateListener.of((update) => update.docChanged && change.current(update.state.doc.toString())),
        ],
      }),
    })
    editor.current = view
    return () => view.destroy()
  }, [label])
  // The text can also change outside, when it is read from the file again. An
  // effect that runs after the paint could see newer typing in the editor than
  // in text, and undo it.
  useLayoutEffect(() => {
    const view = editor.current!
    if (view.state.doc.toString() !== text) view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text } })
  }, [text])
  useEffect(() => {
    const view = editor.current!
    view.dispatch(setDiagnostics(view.state, problems.map((problem) => {
      const { from, to, text } = view.state.doc.line(Math.min(Math.max(problem.line, 1), view.state.doc.lines))
      return { from: from + text.length - text.trimStart().length, to, severity: problem.warning ? "warning" : "error", message: problem.message }
    })))
  }, [problems])
  useEffect(() => {
    if (!line) return
    const view = editor.current!
    const { to } = view.state.doc.line(Math.min(line.number, view.state.doc.lines))
    view.dispatch({ selection: { anchor: to }, effects: EditorView.scrollIntoView(to, { y: "center" }) })
    view.focus()
  }, [line])
  return <div ref={host} role="group" aria-label={label} aria-describedby={describedBy} className="rounded-md border focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50" />
}

// CodeChanges shows how a text differs from the one before.
export function CodeChanges({ label, before, after }: { label: string; before: string; after: string }) {
  const host = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const root = rootOf(host.current!)
    const view = new EditorView({
      parent: root, root,
      state: EditorState.create({
        doc: after,
        extensions: [
          common, EditorState.readOnly.of(true), EditorView.editable.of(false),
          EditorView.contentAttributes.of({ "aria-label": label, tabindex: "0" }),
          unifiedMergeView({ original: before, mergeControls: false, gutter: false, collapseUnchanged: {} }),
        ],
      }),
    })
    return () => view.destroy()
  }, [label, before, after])
  return <div ref={host} className="rounded-md border" />
}
