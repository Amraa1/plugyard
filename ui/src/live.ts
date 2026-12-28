import { useEffect, useRef } from "react"
import { managementStream } from "./session"

type Listener = {
  onEvent: (event: string, data: unknown) => void
  onLost: () => void
  onExpired: () => void
}

// useLive keeps one event stream open for the tab and reconnects it.
export function useLive(connected: boolean, listener: Listener) {
  const latest = useRef(listener)
  latest.current = listener
  useEffect(() => {
    if (!connected) return
    const controller = new AbortController()
    async function follow() {
      while (!controller.signal.aborted) {
        try {
          await managementStream("/_ui/events", (event, data) => latest.current.onEvent(event, data), controller.signal)
        } catch (error) {
          if (error instanceof Error && error.message === "unauthorized") {
            latest.current.onExpired()
            return
          }
        }
        if (controller.signal.aborted) return
        latest.current.onLost()
        await new Promise((resolve) => setTimeout(resolve, 1000))
      }
    }
    void follow()
    return () => controller.abort()
  }, [connected])
}
