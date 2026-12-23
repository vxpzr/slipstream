// Stops a release whose version isn't the one that the app has.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

const read = (file) => readFileSync(join(import.meta.dirname, 'windows', file), 'utf8')
const wanted = process.env.SLIPSTREAM_VERSION
const app = JSON.parse(read('info.json')).fixed.product_version
const installer = /INFO_PRODUCTVERSION "([^"]*)"/.exec(read('nsis/wails_tools.nsh'))?.[1]
if (app !== wanted || installer !== wanted) {
  console.error(`The release is ${wanted}, but the app says ${app} and its installer says ${installer}.`)
  process.exit(1)
}
console.log(`Version ${app}`)
