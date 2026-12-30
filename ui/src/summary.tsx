import type { ReactNode } from "react"
import { ChevronRight } from "lucide-react"

// Summary is the line that opens and closes a details element. Its arrow looks
// the same everywhere.
export function Summary({ strong, children }: { strong?: boolean; children: ReactNode }) {
  return <summary className="fold" data-strong={strong}><ChevronRight size={14} aria-hidden />{children}</summary>
}
