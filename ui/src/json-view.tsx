import { useEffect, useRef } from "react"
import { json } from "@codemirror/lang-json"
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language"
import { EditorState } from "@codemirror/state"
import { EditorView } from "@codemirror/view"
import { tags } from "@lezer/highlight"

const theme = EditorView.theme({
  "&": { color: "var(--foreground)", backgroundColor: "transparent", fontSize: "12px" },
  "&.cm-focused": { outline: "2px solid var(--ring)", outlineOffset: "2px" },
  ".cm-scroller": { fontFamily: '"Geist Mono", monospace', lineHeight: "1.6" },
  ".cm-content": { padding: "0" },
  ".cm-line": { padding: "0" },
})
const colors = HighlightStyle.define([
  { tag: tags.propertyName, color: "var(--foreground)", fontWeight: "550" },
  { tag: tags.string, color: "var(--json-string)" },
  { tag: [tags.number, tags.bool, tags.null], color: "var(--json-value)" },
  { tag: tags.punctuation, color: "var(--muted-foreground)" },
])

// JsonView shows JSON that cannot be edited. The page's security policy
// refuses the style elements that CodeMirror adds to a document. In a shadow
// root it uses style sheet objects, which are allowed.
export default function JsonView({ label, text }: { label: string; text: string }) {
  const host = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const root = host.current!.shadowRoot ?? host.current!.attachShadow({ mode: "open" })
    const view = new EditorView({
      parent: root, root,
      state: EditorState.create({
        doc: text,
        extensions: [
          json(), theme, syntaxHighlighting(colors), EditorView.lineWrapping,
          EditorState.readOnly.of(true), EditorView.editable.of(false),
          EditorView.contentAttributes.of({ "aria-label": label, tabindex: "0" }),
        ],
      }),
    })
    return () => view.destroy()
  }, [label, text])
  return <div ref={host} />
}
