// Stands in for GitHub in test-installer.ps1, offering an installer as the latest release.
// Usage: node pretend-release.mjs <installer>
import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { createServer } from 'node:http'

const file = readFileSync(process.argv[2])
const version = JSON.parse(readFileSync(new URL('info.json', import.meta.url), 'utf8')).fixed.product_version
const release = {
  tag_name: `v${version}`,
  assets: [{
    name: 'Slipstream-Setup.exe', size: file.length,
    browser_download_url: 'http://127.0.0.1:9556/files/Slipstream-Setup.exe',
    digest: `sha256:${createHash('sha256').update(file).digest('hex')}`,
  }],
}
createServer((request, response) => response.end(request.url === '/latest' ? JSON.stringify(release) : file)).listen(9556, '127.0.0.1')
