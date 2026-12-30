import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentProps } from "react"

// Keep these addresses in step with the pages in internal/webui/webui.go.
export const routes = { overview: "/", chargers: "/chargers", create: "/create", site: "/create-site", guide: "/first-charge", logs: "/logs", files: "/files", models: "/models", scenarios: "/scenarios", preferences: "/preferences", help: "/help" } as const
export type Page = keyof typeof routes

// A charge point ID is only unique within its site.
export type ChargerRef = { site: string; id: string }
export type Address = Page | ChargerRef

function href(to: Address) {
  return typeof to === "string" ? routes[to]
    : routes.chargers + "/" + encodeURIComponent(to.site) + "/" + encodeURIComponent(to.id)
}

function currentAddress(): Address {
  const pages = Object.keys(routes) as Page[]
  const page = pages.find((page) => routes[page] === location.pathname)
  if (page) return page
  const [site, id] = location.pathname.slice(routes.chargers.length + 1).split("/")
  try {
    if (id) return { site: decodeURIComponent(site), id: decodeURIComponent(id) }
  } catch { /* Not an address that this interface made. */ }
  return "overview"
}

// usePage follows the address and moves focus to the new page's heading, so a
// keyboard or screen reader user continues from the content.
export function usePage() {
  const [visit, setVisit] = useState({ address: currentAddress(), count: 0 })
  const arrive = useCallback(() => setVisit(({ count }) => ({ address: currentAddress(), count: count + 1 })), [])
  const navigate = useCallback((to: Address) => {
    if (href(to) !== location.pathname) history.pushState(null, "", href(to))
    window.scrollTo(0, 0)
    arrive()
  }, [arrive])
  useEffect(() => {
    window.addEventListener("popstate", arrive)
    return () => window.removeEventListener("popstate", arrive)
  }, [arrive])
  const focused = useRef(0)
  useLayoutEffect(() => {
    if (visit.count === focused.current) return
    focused.current = visit.count
    const heading = document.querySelector<HTMLElement>("main h1")
    heading?.setAttribute("tabindex", "-1")
    heading?.focus({ preventScroll: true })
  }, [visit])
  return { address: visit.address, navigate }
}

export function PageLink({ page, navigate, onClick, ...props }:
  Omit<ComponentProps<"a">, "href"> & { page: Address; navigate: (page: Address) => void }) {
  return (
    <a {...props} href={href(page)} onClick={(event) => {
      onClick?.(event)
      // Leave new tabs, new windows and downloads to the browser.
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
      event.preventDefault()
      navigate(page)
    }} />
  )
}
