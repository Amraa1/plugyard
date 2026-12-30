import { HighlightStyle } from "@codemirror/language"
import { EditorView } from "@codemirror/view"
import { tags } from "@lezer/highlight"

export const theme = EditorView.theme({
  "&": { color: "var(--foreground)", backgroundColor: "transparent", fontSize: "12px" },
  "&.cm-focused": { outline: "2px solid var(--ring)", outlineOffset: "2px" },
  ".cm-scroller": { fontFamily: '"Geist Mono", monospace', lineHeight: "1.6" },
  ".cm-content": { padding: "0" },
  ".cm-line": { padding: "0" },
})
export const colors = HighlightStyle.define([
  { tag: tags.propertyName, color: "var(--foreground)", fontWeight: "550" },
  { tag: tags.string, color: "var(--json-string)" },
  { tag: [tags.number, tags.bool, tags.null], color: "var(--json-value)" },
  { tag: tags.comment, color: "var(--muted-foreground)" },
  { tag: tags.punctuation, color: "var(--muted-foreground)" },
])
