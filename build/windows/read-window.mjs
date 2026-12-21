// Prints the words in the window of a running copy, once it has some.
const wait = (ms) => new Promise((r) => setTimeout(r, ms))
let page
for (let i = 0; i < 90 && !page; i++) {
  await wait(500)
  page = await fetch('http://127.0.0.1:9337/json').then((r) => r.json()).then((all) => all.find((p) => p.type === 'page'), () => null)
}
if (!page) throw new Error('The window never opened')
const socket = new WebSocket(page.webSocketDebuggerUrl)
await new Promise((r) => (socket.onopen = r))
let text = ''
for (let id = 1; id < 60 && !text.trim(); id++) {
  await wait(500)
  const reply = new Promise((r) => (socket.onmessage = (e) => r(JSON.parse(e.data))))
  socket.send(JSON.stringify({ id, method: 'Runtime.evaluate', params: { expression: 'document.body.innerText' } }))
  text = (await reply).result?.result?.value ?? ''
}
console.log(text.replace(/\s+/g, ' ').trim())
process.exit()
