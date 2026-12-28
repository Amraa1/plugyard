import { useLayoutEffect, useRef, type ReactNode } from "react"

// A shadcn/ui style side sheet on the browser's own modal dialog, which traps
// focus, closes on Escape and returns focus without injecting styles that the
// page's content security policy would block.
export function Sheet({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const close = useRef(onClose)
  close.current = onClose
  // Close before React removes the element, or the browser cannot return focus.
  useLayoutEffect(() => {
    const element = dialog.current!
    element.showModal()
    const wide = matchMedia("(min-width: 48rem)")
    const leave = () => close.current()
    wide.addEventListener("change", leave)
    return () => {
      wide.removeEventListener("change", leave)
      element.close()
    }
  }, [])
  return (
    <dialog ref={dialog} aria-label={label} className="sheet"
      onCancel={(event) => {
        event.preventDefault()
        onClose()
      }}
      onClick={(event) => event.target === dialog.current && onClose()}>
      <div className="flex h-full flex-col">{children}</div>
    </dialog>
  )
}
