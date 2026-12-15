import { createServer } from 'node:http'
import { watch, readFileSync } from 'node:fs'
import { spawn } from 'node:child_process'

const clients = new Set()
let timer,
  building = false,
  dirty = false
function rebuild() {
  if (building) {
    dirty = true
    return
  }
  building = true
  const child = spawn(process.execPath, ['build.mjs'], { stdio: 'inherit', windowsHide: true })
  child.on('close', (code) => {
    building = false
    if (!code) {
      console.log('Built', new Date().toLocaleTimeString())
      for (const c of clients) c.write('data: reload\n\n')
    }
    if (dirty) {
      dirty = false
      rebuild()
    }
  })
}
watch('.', (_, name) => {
  if (!name || !/\.(ts|css|html)$/.test(name)) return
  clearTimeout(timer)
  timer = setTimeout(rebuild, 140)
})
const server = createServer((req, res) => {
  if (req.url === '/changes') {
    res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' })
    res.write(': ready\n\n')
    clients.add(res)
    res.on('close', () => clients.delete(res))
  } else if (req.url === '/') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' })
    res.end(
      readFileSync('../docs/simulator.html', 'utf8').replace(
        '</body>',
        "<script>new EventSource('/changes').onmessage=()=>location.reload()</script></body>",
      ),
    )
  } else {
    res.writeHead(404)
    res.end()
  }
})
server.listen(Number(process.env.PORT ?? 4173), '127.0.0.1', () => {
  console.log('Hotter · http://127.0.0.1:' + server.address().port)
  rebuild()
})
