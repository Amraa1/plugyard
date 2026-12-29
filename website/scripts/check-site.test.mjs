import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { test } from 'node:test'
import { check, published } from './check-site.mjs'

const site = 'https://amraa1.github.io/plugyard/'
const page = (path, body = '', head = '') => `<!DOCTYPE html><html><head><title>Page ${path}</title>
<meta name="description" content="About ${path}."><link rel="canonical" href="${site}${path}">
<link rel="stylesheet" href="/plugyard/site.css">${head}</head><body><h1 id="top">Page</h1>${body}</body></html>`

function fixture(change = {}, options) {
  const files = {
    'site.css': 'a{}', 'logo.png': 'png', '404.html': '<title>Not found</title>',
    'googlef278333ea2bc75a1.html': 'google-site-verification: googlef278333ea2bc75a1.html',
    'sitemap-index.xml': `<loc>${site}sitemap-0.xml</loc>`,
    'sitemap-0.xml': published.map((path) => `<loc>${site}${path}</loc>`).join(''),
  }
  for (const path of published) files[path + 'index.html'] = page(path)
  files['index.html'] = page('', published.map((path) => `<a href="/plugyard/${path}#top">x</a>`).join('')
    + '<a href="./cli/">relative</a><a href="https://example.com/nowhere">elsewhere</a><img src="/plugyard/logo.png" alt="">',
  '<script type="application/ld+json">{"@context":"https://schema.org","@type":"WebSite"}</script>')
  Object.assign(files, change)
  const folder = mkdtempSync(join(tmpdir(), 'site-'))
  try {
    for (const [name, content] of Object.entries(files)) {
      if (content === undefined) continue
      mkdirSync(dirname(join(folder, name)), { recursive: true })
      writeFileSync(join(folder, name), content)
    }
    return check(folder, options)
  } finally {
    rmSync(folder, { recursive: true, force: true })
  }
}

test('a sound site has no problems', () => {
  assert.deepEqual(fixture(), { problems: [], warnings: [], pages: published.length })
})

const cli = (body, head) => ({ 'cli/index.html': page('cli/', body, head) })
for (const [name, change, expected] of [
  ['a broken link', cli('<a href="/plugyard/nowhere/">x</a>'), /cli\/: the link \/plugyard\/nowhere\/ does not exist/],
  ['a link without its slash', cli('<a href="/plugyard/api">x</a>'), /needs a slash at the end/],
  ['a link outside the base path', cli('<a href="/api/">x</a>'), /is outside \/plugyard\//],
  ['a broken fragment', cli('<a href="../api/#gone">x</a>'), /leads to a place that does not exist/],
  ['a missing image', cli('<img src="gone.png" alt="A charger">'), /gone\.png does not exist/],
  ['a missing script', cli('<script src="/plugyard/gone.js"></script>'), /gone\.js does not exist/],
  ['a missing alt attribute', cli('<img src="/plugyard/logo.png">'), /logo\.png has no alt attribute/],
  ['structured data that is not JSON', cli('', '<script type="application/ld+json">{"@context":</script>'), /structured data is not JSON/],
  ['structured data without a type', cli('', '<script type="application/ld+json">{"@context":"https://schema.org"}</script>'), /without @type/],
  ['a second title', cli('', '<title>Again</title>'), /has 2 titles/],
  ['a shared description', { 'cli/index.html': page('cli/').replace('About cli/.', 'About api/.') }, /same description as/],
  ['a wrong canonical', { 'cli/index.html': page('cli/').replace(site + 'cli/', site + 'cli') }, /its canonical is/],
  ['a page kept from the index', cli('', '<meta name="robots" content="noindex">'), /not to be indexed/],
  ['a relative preview image', cli('', '<meta property="og:image" content="/plugyard/logo.png">'), /needs an absolute address/],
  ['a page that nothing leads to', { 'new/index.html': page('new/'), 'sitemap-0.xml': [...published, 'new/'].map((path) => `<loc>${site}${path}</loc>`).join('') }, /new\/: no link leads here/],
  ['a page missing from the sitemap', { 'sitemap-0.xml': published.slice(1).map((path) => `<loc>${site}${path}</loc>`).join('') }, /the sitemap leaves it out/],
  ['a sitemap entry without a page', { 'sitemap-0.xml': [...published, 'gone/'].map((path) => `<loc>${site}${path}</loc>`).join('') }, /gone\/, which is not a public page/],
  ['a published address that is gone', { 'docker/index.html': undefined }, /docker\/: this published address is gone/],
  ['a missing verification file', { 'googlef278333ea2bc75a1.html': undefined }, /verification file is missing or changed/],
  ['a changed verification file', { 'googlef278333ea2bc75a1.html': 'hello' }, /verification file is missing or changed/],
]) {
  test(`finds ${name}`, () => {
    const { problems } = fixture(change)
    assert.ok(problems.some((problem) => expected.test(problem)), problems.join('\n') || 'no problems found')
  })
}

test('a heavy page is a warning', () => {
  const { problems, warnings } = fixture({ 'site.css': 'a'.repeat(151 * 1024) })
  assert.deepEqual(problems, [])
  assert.equal(warnings.length, published.length)
  assert.match(warnings[0], /style weighs 151 KB/)
})

test('finds analytics in a build that is not published', () => {
  const change = { 'code.js': 'load("https://www.googletagmanager.com/gtag/js")' }
  assert.deepEqual(fixture(change).problems, ['code.js: has analytics, which only the published website may have'])
  assert.deepEqual(fixture(change, { analytics: true }).problems, [])
})
