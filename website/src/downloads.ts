export const repository = 'https://github.com/Amraa1/plugyard'
export const latest = repository + '/releases/latest/download/'
export const files = [
  { os: 'windows', arch: 'amd64', system: 'Windows', file: 'plugyard_windows_amd64_setup.exe' },
  { os: 'windows', arch: 'arm64', system: 'Windows', file: 'plugyard_windows_arm64_setup.exe' },
  { os: 'windows', arch: 'amd64', system: 'Windows', file: 'plugyard_windows_amd64.zip' },
  { os: 'windows', arch: 'arm64', system: 'Windows', file: 'plugyard_windows_arm64.zip' },
  { os: 'darwin', arch: 'arm64', system: 'macOS', file: 'plugyard_darwin_arm64.tar.gz' },
  { os: 'darwin', arch: 'amd64', system: 'macOS', file: 'plugyard_darwin_amd64.tar.gz' },
  { os: 'linux', arch: 'amd64', system: 'Linux', file: 'plugyard_linux_amd64.tar.gz' },
  { os: 'linux', arch: 'arm64', system: 'Linux', file: 'plugyard_linux_arm64.tar.gz' },
]
export const processors: Record<string, Record<string, string>> = {
  windows: { amd64: 'Intel or AMD', arm64: 'ARM' },
  darwin: { arm64: 'Apple silicon', amd64: 'Intel' },
  linux: { amd64: 'x86-64', arm64: 'ARM64' },
}
