// Google Analytics for the public website. Nothing is requested from Google
// before the visitor agrees, and events carry no text from the page.
const key = 'plugyard-analytics'
const host = 'amraa1.github.io'
type Tag = (...args: unknown[]) => void

class SiteAnalytics extends HTMLElement {
  connectedCallback() {
    if (location.hostname !== host) return
    // Inside the article, the table of contents would lie on top of it.
    if (this.parentElement !== document.body) return void document.body.append(this)
    const answer = localStorage.getItem(key)
    if (answer === 'yes') this.start()
    else this.hidden = answer === 'no'
    this.addEventListener('click', (event) => {
      const choice = (event.target as HTMLElement).dataset.answer
      if (choice) this.choose(choice)
    })
    for (const button of document.querySelectorAll('[data-analytics-settings]')) {
      button.addEventListener('click', () => { this.hidden = false; this.querySelector('button')!.focus() })
    }
  }

  choose(answer: string) {
    const before = localStorage.getItem(key)
    localStorage.setItem(key, answer)
    this.hidden = true
    if (answer === 'yes' && before !== 'yes') this.start()
    if (answer === 'no' && before === 'yes') {
      for (const name of document.cookie.split('; ').map((c) => c.split('=')[0]).filter((c) => c.startsWith('_ga'))) {
        for (const domain of ['', `; domain=${host}`, `; domain=.${host}`]) document.cookie = `${name}=; path=/; max-age=0${domain}`
      }
      location.reload() // Without the code of Google.
    }
  }

  start() {
    const id = this.dataset.id!
    const page = location.origin + location.pathname
    const layer = ((window as unknown as { dataLayer: unknown[] }).dataLayer ??= [])
    // Google's script reads the arguments object, not an array.
    const tag: Tag = function () { layer.push(arguments) }
    tag('js', new Date())
    tag('config', id, { page_location: page, allow_google_signals: false, allow_ad_personalization_signals: false })
    const script = document.createElement('script')
    script.async = true
    script.src = 'https://www.googletagmanager.com/gtag/js?id=' + id
    document.head.append(script)

    document.addEventListener('click', (event) => {
      const target = event.target as HTMLElement
      const href = target.closest('a')?.href ?? ''
      if (href.includes('/releases/latest/download/')) tag('event', 'download', { file: href.split('/').pop() })
      else if (href.startsWith('https://github.com/Amraa1/plugyard')) tag('event', 'github_click')
      if (target.closest('.expressive-code .copy button')) tag('event', 'command_copy')
    })
    // A guide counts as read at its end, after at least 30 seconds.
    const end = document.querySelector('footer')
    if (end && document.querySelector('starlight-toc')) {
      const opened = Date.now()
      const observer = new IntersectionObserver((entries) => {
        if (!entries.some((e) => e.isIntersecting) || Date.now() - opened < 30_000) return
        observer.disconnect()
        tag('event', 'guide_read')
      })
      observer.observe(end)
    }
  }
}
customElements.define('site-analytics', SiteAnalytics)
