import type { ReactNode } from "react"
import { cn } from "cn"
import { Alert, AlertDescription } from "@/components/ui/alert"

// A full-width strip. Give it a role only when it appears in response to something.
export function Notice({ role, tone = "warning", children, action }: {
  role?: "status" | "alert"; tone?: "warning" | "plain"; children: ReactNode; action?: ReactNode
}) {
  return (
    <Alert role={role} className={cn("flex items-center gap-3 rounded-none border-0 px-5 py-2.5",
      tone === "warning" ? "bg-warning/6 text-warning" : "bg-muted")}>
      <AlertDescription className="block flex-1 text-[13px] text-current">{children}</AlertDescription>
      {action}
    </Alert>
  )
}
