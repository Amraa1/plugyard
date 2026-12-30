import { useEffect, useRef } from "react"
import { json } from "@codemirror/lang-json"
import { syntaxHighlighting } from "@codemirror/language"
import { EditorState } from "@codemirror/state"
import { EditorView } from "@codemirror/view"
import { colors, theme } from "./code-theme"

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
