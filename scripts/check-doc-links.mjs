// Check local Markdown links in repository guidance, specs and ADRs.
// Website routes are generated and checked separately by the docs workflow.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join, resolve, relative, sep } from 'node:path';

const files = ['AGENTS.md', 'CLAUDE.md', 'CONTEXT.md',
  ...readdirSync('docs', {recursive:true}).filter(f => f.endsWith('.md')).map(f => join('docs',f))];
const markdown = file => readFileSync(file, 'utf8').replace(/^\x60{3}[\s\S]*?^\x60{3}/gm, code => code.replace(/[^\n]/g, ''));
const slug = s => s.trim().toLowerCase().replace(/[^\p{L}\p{N}_ -]/gu, '').replaceAll(' ', '-');
let count = 0;
for (const file of files) {
  const body = markdown(file);
  for (const match of body.matchAll(/\]\(([^)\s]+)\)/g)) {
    const href = match[1];
    if (/^(?:[a-z]+:|\/\/)/i.test(href)) continue;
    const [path, fragment] = href.split('#').map(decodeURIComponent);
    const target = path ? resolve(dirname(file), path) : resolve(file);
    const outside = relative('.',target).split(sep)[0] === '..';
    const found = !outside && existsSync(target) && (!fragment || !target.endsWith('.md') ||
      [...markdown(target).matchAll(/^#{1,6}\s+(.+)$/gm)].some(m => slug(m[1]) === fragment));
    if (!found) {
      console.error(file, 'line', body.slice(0,match.index).split('\n').length, 'broken local link', href);
      process.exitCode = 1;
    }
    count++;
  }
}
console.log('Checked', count, 'local links in', files.length, 'documents');
