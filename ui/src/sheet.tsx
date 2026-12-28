import { useEffect, useRef, type ReactNode } from "react"
import { Modal } from "./modal"

// A shadcn/ui style side sheet for narrow screens.
export function Sheet({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => {
    const wide = matchMedia("(min-width: 48rem)")
    const leave = () => close.current()
    wide.addEventListener("change", leave)
    return () => wide.removeEventListener("change", leave)
  }, [])
  return (
    <Modal label={label} className="sheet" onClose={onClose}>
      <div className="flex h-full flex-col">{children}</div>
    </Modal>
  )
}
