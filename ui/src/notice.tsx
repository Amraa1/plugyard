import type { ReactNode } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"

// A full-width strip. Give it a role only when it appears in response to something.
export function Notice({ role, children, action }: {
  role?: "status" | "alert"; children: ReactNode; action?: ReactNode
}) {
  return (
    <Alert role={role} className="flex items-center gap-3 rounded-none border-0 bg-warning/6 px-5 py-2.5 text-warning">
      <AlertDescription className="block flex-1 text-[13px] text-current">{children}</AlertDescription>
      {action}
    </Alert>
  )
}
