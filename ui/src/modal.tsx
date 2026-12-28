import { useLayoutEffect, useRef, type ReactNode } from "react"

// The browser's own modal dialog, which traps focus, closes on Escape and
// returns focus without injecting styles that the page's content security
// policy would block.
export function Modal({ label, className, onClose, children }: {
  label: string; className: string; onClose: () => void; children: ReactNode
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  // Close before React removes the element, or the browser cannot return focus.
  useLayoutEffect(() => {
    const element = dialog.current!
    element.showModal()
    return () => element.close()
  }, [])
  return (
    <dialog ref={dialog} aria-label={label} className={className}
      onCancel={(event) => {
        event.preventDefault()
        onClose()
      }}
      onClick={(event) => event.target === dialog.current && onClose()}>
      {children}
    </dialog>
  )
}
