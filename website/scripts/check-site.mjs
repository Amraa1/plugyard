// Checks the generated site as a search engine sees it: without JavaScript.
//
//   node scripts/check-site.mjs [folder]     the folder defaults to dist
//
// Problems fail the check. Pages that grow too heavy only give a warning.
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative, resolve, sep } from 'node:path'
import { pathToFileURL } from 'node:url'
import { parse } from 'parse5'

const origin = 'https://amraa1.github.io'
const base = '/plugyard/'
const verification = 'googlef278333ea2bc75a1.html'
// Published addresses. Links and search results lead here, so they stay.
export const published = [
  '', 'ai-agents/', 'api/', 'cli/', 'contributing/', 'docker/', 'download/', 'guides/charging-transaction/',
  'guides/multiple-stations/', 'guides/offline-recovery/', 'guides/smart-charging/', 'ocpp-features/', 'privacy/', 'quickstart/', 'scenarios/', 'web-ui/',
  'sites-and-chargers/ocpp-16/', 'sites-and-chargers/ocpp-201/',
]
// Kilobytes as they are on disk, before compression.
const budget = { page: 200, script: 200, style: 150, image: 400 }

function* elements(node) {
  if (node.tagName) yield node
  for (const child of node.childNodes ?? []) yield* elements(child)
}
const attributes = (node) => Object.fromEntries(node.attrs.map(({ name, value }) => [name, value]))
const text = (node) => (node.value ?? '') + (node.childNodes ?? []).map(text).join('')

function files(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) =>
    entry.isDirectory() ? files(join(dir, entry.name)) : [join(dir, entry.name)])
}

function readPage(html) {
  const page = { titles: [], descriptions: [], canonicals: [], headings: [], ids: new Set(), links: [], assets: [], missingAlt: [], data: [], noindex: false }
  for (const node of elements(parse(html))) {
    const a = attributes(node)
    if (a.id) page.ids.add(a.id)
    switch (node.tagName) {
      case 'title':
        if (node.parentNode.tagName === 'head') page.titles.push(text(node).trim())
        break
      case 'h1': page.headings.push(text(node).trim()); break
      case 'meta':
        if (a.name === 'description') page.descriptions.push((a.content ?? '').trim())
        if (/^(robots|googlebot)$/i.test(a.name ?? '') && /noindex|none/i.test(a.content ?? '')) page.noindex = true
        if (/^(og|twitter):image$/.test(a.property ?? a.name ?? '')) page.assets.push({ url: a.content, kind: 'social' })
        break
      case 'link': {
        const rel = (a.rel ?? '').toLowerCase().split(/\s+/)
        if (rel.includes('canonical')) page.canonicals.push(a.href)
        else if (a.href) page.assets.push({ url: a.href, kind: rel.includes('stylesheet') ? 'style' : 'other' })
        break
      }
      case 'a': if (a.href !== undefined) page.links.push(a.href); break
      case 'img':
        if (a.alt === undefined) page.missingAlt.push(a.src)
        if (a.src) page.assets.push({ url: a.src, kind: 'image' })
        for (const part of (a.srcset ?? '').split(',')) if (part.trim()) page.assets.push({ url: part.trim().split(/\s+/)[0], kind: 'other' })
        break
      case 'source': case 'video':
        for (const url of [a.src, a.poster]) if (url) page.assets.push({ url, kind: 'other' })
        break
      case 'script':
        if (a.src) page.assets.push({ url: a.src, kind: 'script' })
        if (a.type === 'application/ld+json') page.data.push(text(node))
        break
    }
  }
  return page
}

function structuredDataProblem(source) {
  let data
  try { data = JSON.parse(source) } catch (error) { return `is not JSON: ${error.message}` }
  for (const item of [data].flat()) {
    if (!/^https?:\/\/schema\.org\/?$/.test(item?.['@context'])) return 'has no schema.org @context'
    for (const thing of item['@graph'] ?? [item]) if (!thing?.['@type']) return 'has an item without @type'
  }
}

export function check(folder, { analytics = false } = {}) {
  const problems = [], warnings = []
  const all = new Map(files(folder).map((file) => [relative(folder, file).split(sep).join('/'), file]))
  if (!analytics) {
    for (const [path, file] of all) {
      if (/\.(html|js)$/.test(path) && readFileSync(file, 'utf8').includes('googletagmanager')) problems.push(`${path}: has analytics, which only the published website may have`)
    }
  }
  const pages = new Map()
  for (const [path, file] of all) {
    if (!path.endsWith('.html') || path === '404.html' || path === verification || path.startsWith('pagefind/')) continue
    if (path !== 'index.html' && !path.endsWith('/index.html')) {
      problems.push(`${path}: a page needs an address that ends in a slash`)
      continue
    }
    pages.set(path.slice(0, -'index.html'.length), readPage(readFileSync(file, 'utf8')))
  }

  // resolveURL gives the site's own file or page behind a URL, or nothing for
  // one that leads elsewhere.
  const resolveURL = (url, from) => {
    const target = new URL(url, origin + base + from)
    if (target.origin !== origin) return
    if (!target.pathname.startsWith(base)) return { missing: `is outside ${base}` }
    const path = decodeURIComponent(target.pathname.slice(base.length))
    if (pages.has(path)) return { page: path, fragment: decodeURIComponent(target.hash.slice(1)) }
    if (all.has(path)) return { file: path }
    return { missing: pages.has(path + '/') ? 'needs a slash at the end' : 'does not exist' }
  }

  const seen = { title: new Map(), description: new Map() }
  for (const [path, page] of pages) {
    const at = base + path
    const only = (name, values) => {
      if (values.length !== 1 || !values[0]) return problems.push(`${at}: has ${values.filter(Boolean).length} ${name}s, needs 1`)
      if (!seen[name]) return
      if (seen[name].has(values[0])) problems.push(`${at}: has the same ${name} as ${seen[name].get(values[0])}`)
      seen[name].set(values[0], at)
    }
    only('title', page.titles)
    only('description', page.descriptions)
    only('h1 heading', page.headings)
    if (page.canonicals.length !== 1 || page.canonicals[0] !== origin + at) problems.push(`${at}: its canonical is ${page.canonicals.join(', ') || 'missing'}, needs ${origin + at}`)
    if (page.noindex) problems.push(`${at}: asks not to be indexed`)
    for (const src of page.missingAlt) problems.push(`${at}: the image ${src} has no alt attribute`)
    for (const data of page.data) {
      const problem = structuredDataProblem(data)
      if (problem) problems.push(`${at}: its structured data ${problem}`)
    }

    const weight = { page: statSync(all.get(path + 'index.html')).size, script: 0, style: 0, image: 0 }
    for (const { url, kind } of page.assets) {
      if (url.startsWith('data:')) continue
      if (kind === 'social' && !/^https:\/\//.test(url)) problems.push(`${at}: the preview image ${url} needs an absolute address`)
      const target = resolveURL(url, path)
      if (target?.missing) problems.push(`${at}: ${url} ${target.missing}`)
      else if (target?.file && kind in weight) weight[kind] += statSync(all.get(target.file)).size
    }
    for (const [kind, size] of Object.entries(weight)) {
      if (size > budget[kind] * 1024) warnings.push(`${at}: ${kind} weighs ${Math.round(size / 1024)} KB, more than ${budget[kind]} KB`)
    }
    page.to = []
    for (const url of page.links) {
      if (/^(mailto|tel):/.test(url)) continue
      const target = resolveURL(url, path)
      if (target?.missing) problems.push(`${at}: the link ${url} ${target.missing}`)
      if (target?.page === undefined) continue
      page.to.push(target.page)
      if (target.fragment && !pages.get(target.page).ids.has(target.fragment)) problems.push(`${at}: the link ${url} leads to a place that does not exist`)
    }
  }

  const reached = new Set(), queue = pages.has('') ? [''] : []
  while (queue.length) {
    const path = queue.pop()
    if (reached.has(path)) continue
    reached.add(path)
    queue.push(...pages.get(path).to)
  }
  for (const path of pages.keys()) if (!reached.has(path)) problems.push(`${base + path}: no link leads here from the homepage`)
  for (const path of published) if (!pages.has(path)) problems.push(`${base + path}: this published address is gone`)

  const locations = (name) => {
    if (all.has(name)) return [...readFileSync(all.get(name), 'utf8').matchAll(/<loc>([^<]*)<\/loc>/g)].map((m) => m[1])
    problems.push(`${base + name}: is missing`)
    return []
  }
  const listed = new Set(locations('sitemap-index.xml').flatMap((url) => locations(url.replace(origin + base, ''))))
  for (const path of pages.keys()) if (!listed.delete(origin + base + path)) problems.push(`${base + path}: the sitemap leaves it out`)
  for (const url of listed) problems.push(`the sitemap lists ${url}, which is not a public page`)

  const proof = all.get(verification)
  if (!proof || readFileSync(proof, 'utf8').trim() !== `google-site-verification: ${verification}`) problems.push(`${base + verification}: Google's verification file is missing or changed`)
  return { problems, warnings, pages: pages.size }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const { problems, warnings, pages } = check(resolve(process.argv[2] ?? 'dist'), { analytics: Boolean(process.env.PUBLIC_GA_ID) })
  const ci = Boolean(process.env.GITHUB_ACTIONS)
  for (const warning of warnings) console.log((ci ? '::warning::' : 'Warning: ') + warning)
  for (const problem of problems) console.error((ci ? '::error::' : '') + problem)
  console.log(`Checked ${pages} pages: ${problems.length} problems, ${warnings.length} warnings.`)
  if (problems.length) process.exitCode = 1
}
