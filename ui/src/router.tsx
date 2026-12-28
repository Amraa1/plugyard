import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentProps } from "react"

// Keep these addresses in step with the pages in internal/webui/webui.go.
export const routes = { overview: "/", create: "/create", preferences: "/preferences", help: "/help" } as const
export type Page = keyof typeof routes

function currentPage(): Page {
  const pages = Object.keys(routes) as Page[]
  return pages.find((page) => routes[page] === location.pathname) ?? "overview"
}

// usePage follows the address and moves focus to the new page's heading, so a
// keyboard or screen reader user continues from the content.
export function usePage() {
  const [visit, setVisit] = useState({ page: currentPage(), count: 0 })
  const arrive = useCallback(() => setVisit(({ count }) => ({ page: currentPage(), count: count + 1 })), [])
  const navigate = useCallback((page: Page) => {
    if (page !== currentPage()) history.pushState(null, "", routes[page])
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
  return { page: visit.page, navigate }
}

export function PageLink({ page, navigate, onClick, ...props }:
  Omit<ComponentProps<"a">, "href"> & { page: Page; navigate: (page: Page) => void }) {
  return (
    <a {...props} href={routes[page]} onClick={(event) => {
      onClick?.(event)
      // Leave new tabs, new windows and downloads to the browser.
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
      event.preventDefault()
      navigate(page)
    }} />
  )
}
