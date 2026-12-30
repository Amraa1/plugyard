import { Fragment, type ReactNode } from "react"
import type { Values } from "./messages"

// Rich fills a message with elements, such as a command set in code.
export function Rich<Text extends string>({ text, values }: { text: Text; values: Values<Text, ReactNode> }) {
  return text
    .split(/\{(\w+)\}/)
    .map((part, i) => <Fragment key={i}>{i % 2 ? (values as Record<string, ReactNode>)[part] : part}</Fragment>)
}
