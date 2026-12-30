// Checks that every file the download page offers exists in the latest stable
// release. The website is only published when it does, so release first.
import { files, latest } from '../src/downloads.ts'

const names = [...files.map((f) => f.file), 'checksums.txt']
const missing = (await Promise.all(names.map(async (name) => {
  const response = await fetch(latest + name, { method: 'HEAD' })
  return response.ok ? undefined : `${name}: ${response.status}`
}))).filter(Boolean)
if (missing.length) {
  console.error('The latest stable release does not have:\n' + missing.join('\n') + '\nPublish the release first, then run this workflow again.')
  process.exitCode = 1
} else {
  console.log(`The latest stable release has all ${names.length} files.`)
}
