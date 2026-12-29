import { defineRouteMiddleware } from '@astrojs/starlight/route-data'
import { repository } from './downloads'

const home = 'https://amraa1.github.io/plugyard/'

// What each page is, for search engines and link previews.
export const onRequest = defineRouteMiddleware((context) => {
  const { entry, head, id } = context.locals.starlightRoute
  if (id === '404') return
  const url = new URL(context.url.pathname, home).href
  const { title, description } = entry.data
  const website = { '@type': 'WebSite', '@id': home + '#website', name: 'Plugyard', url: home }
  const graph = url === home ? [website, {
    '@type': 'SoftwareApplication',
    name: 'Plugyard',
    description,
    url: home,
    applicationCategory: 'DeveloperApplication',
    operatingSystem: 'Windows, macOS, Linux',
    downloadUrl: home + 'download/',
    license: repository + '/blob/main/LICENSE',
    image: home + 'social.png',
    offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD' },
  }] : [{
    '@type': 'TechArticle', headline: title, description, url, inLanguage: 'en',
    isPartOf: { '@type': 'WebSite', '@id': home + '#website', name: 'Plugyard', url: home },
  }, {
    '@type': 'BreadcrumbList',
    itemListElement: [
      { '@type': 'ListItem', position: 1, name: 'Plugyard', item: home },
      { '@type': 'ListItem', position: 2, name: title, item: url },
    ],
  }]
  head.push(
    { tag: 'meta', attrs: { property: 'og:image', content: home + 'social.png' } },
    { tag: 'meta', attrs: { property: 'og:image:alt', content: 'The Plugyard overview with simulated chargers, their power and their OCPP messages.' } },
    { tag: 'script', attrs: { type: 'application/ld+json' }, content: JSON.stringify({ '@context': 'https://schema.org', '@graph': graph }) },
  )
})
