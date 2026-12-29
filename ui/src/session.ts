const key = "plugyard.session"
let session = ""

// Only send the tab credential to private routes on this listener.
export function managementRequest(path: string, options: RequestInit = {}) {
  const url = new URL(path, location.origin)
  if (url.origin !== location.origin || !url.pathname.startsWith("/_ui/")) {
    throw new Error("Invalid management path")
  }
  const headers = new Headers(options.headers)
  headers.set("Authorization", "Bearer " + session)
  return fetch(url, { ...options, headers, credentials: "omit", redirect: "error", mode: "same-origin" })
}

export async function connect() {
  const launch = new URLSearchParams(location.hash.slice(1)).get("launch")
  if (launch !== null) history.replaceState(null, "", location.pathname)
  try {
    if (launch) {
      const response = await fetch("/_ui/session", {
        method: "POST",
        headers: { Authorization: "Bearer " + launch },
        credentials: "omit", redirect: "error", mode: "same-origin",
      })
      if (!response.ok) return false
      session = await response.text()
      try {
        sessionStorage.setItem(key, session)
      } catch { /* Keep the session in memory when storage is disabled. */ }
      return true
    }
    session = sessionStorage.getItem(key) ?? ""
    if (!session) return false
    if ((await managementRequest("/_ui/session")).ok) return true
    session = ""
    sessionStorage.removeItem(key)
  } catch { /* Show the same recovery instructions without logging credentials. */ }
  return false
}

export async function managementStream(
  path: string,
  onEvent: (event: string, data: unknown) => void,
  signal: AbortSignal,
) {
  const response = await managementRequest(path, {
    headers: { Accept: "text/event-stream" },
    signal,
  })
  if (response.status === 401 || response.status === 403) {
    throw new Error("unauthorized")
  }
  if (!response.ok || !response.body) throw new Error("stream unavailable")
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ""
  let event = ""
  let data = ""
  while (true) {
    const { done, value } = await reader.read()
    if (done) return
    buffer += decoder.decode(value, { stream: true })
    for (;;) {
      const boundary = buffer.indexOf("\n\n")
      if (boundary < 0) break
      const block = buffer.slice(0, boundary)
      buffer = buffer.slice(boundary + 2)
      event = ""
      data = ""
      for (const line of block.split("\n")) {
        if (line.startsWith("event: ")) event = line.slice(7)
        if (line.startsWith("data: ")) data = line.slice(6)
      }
      if (event && data) {
        onEvent(event, JSON.parse(data))
      }
    }
  }
}
