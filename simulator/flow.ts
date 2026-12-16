import { requestEvents, type Note } from './events.ts'
import { reasons, topic } from './purpose.ts'
import { binOffset, fifoSummary, counts, explain, explainStage, stage } from './teaching.ts'
import { bin, lower, type Event, type Shard } from './model.ts'
import { Replay } from './traces.ts'
import { fmt, key, pct, t } from './text.ts'

const $ = (id: string) => document.getElementById(id)!
type Pt = [number, number]
type Region = {
  x: number
  y: number
  w: number
  h: number
  text: string
  id: number
  slot?: number
  group?: number
  ghost?: number
}
const mint = '#56e9bd',
  amber = '#ff985c',
  blue = '#98baff',
  purple = '#cf9bff',
  red = '#ff867d',
  dim = '#93a6bd',
  ink = '#e6effa'
const fraction = (x: number, a: number, b: number) => Math.min(1, Math.max(0, (x - a) / (b - a)))
const lerp = (a: number, b: number, x: number) => a + (b - a) * x
const ease = (x: number) => x * x * (3 - 2 * x)
const num = (x: number) => String(Number(x.toFixed(3)))
const mid = (a: Pt, b: Pt, x: number): Pt => [lerp(a[0], b[0], x), lerp(a[1], b[1], x)]
function along(p: Pt[], v: number): Pt {
  const n = v * (p.length - 1),
    i = Math.min(p.length - 2, Math.floor(n))
  return mid(p[i], p[i + 1], n - i)
}
const W = 1520
export class Flow {
  el = $('network') as HTMLCanvasElement
  c = this.el.getContext('2d')!
  timeline!: Replay
  r!: Replay
  old?: Shard
  frame = 0
  start = 0
  duration = 0
  zones: Region[] = []
  H = 510
  pinned?: Region
  hover?: Region
  scrub = $('substep') as HTMLInputElement
  progress = 1
  previousGhost?: number
  lastAddresses: number[][] = []
  ghosts: (number | undefined)[] = []
  notes = true
  finished!: () => void
  pause!: () => void
  private events: Note[] = []
  private activeEvent = ''
  selectedEvent = ''
  private cardKey = ''
  private renderEvents() {
    this.events = requestEvents(this.r)
    this.activeEvent = this.selectedEvent = ''
    const e = this.r.last
    $('eventChoices').innerHTML = e
      ? '<strong>P' +
        e.shard +
        ' · t ' +
        this.r.model.shards[e.shard].now +
        '</strong>' +
        this.events
          .map((n) => '<button data-event="' + n.id + '" aria-pressed="false">' + n.label + '</button>')
          .join('')
      : ''
    $('eventNote').textContent = e
      ? ''
      : t(
          'Выберите запрос. Здесь появятся его события и изменения счётчиков.',
          'Choose a request to see its events and counter changes.',
        )
  }
  selectEvent(id: string) {
    const n = this.events.find((x) => x.id === id)
    if (!n) return
    this.pause()
    this.jump(n.at)
    this.selectedEvent = id
    this.showEvent(n.at)
    const area = $('flowArea')
    if (area.scrollWidth > area.clientWidth) {
      const focus: Record<string, number> = {
        chain: 240,
        halve: 813,
        return: 813,
        cms: 813,
        false: 813,
        fit: 1090,
        decay: 1090,
        interval: 1090,
        guard: 1280,
        protect: 1280,
        q: 1280,
        sat: 1280,
        'sat-hit': 1280,
        age: 1280,
        fifo: 355,
      }
      area.scrollLeft = ((focus[n.id] ?? 500) * this.el.clientWidth) / W - area.clientWidth / 2
      this.draw()
    }
  }
  private showEvent(v: number) {
    if (!this.events.length) return
    const n =
      this.events.find((n) => n.id === this.selectedEvent) ??
      this.events.reduce((a, b) => {
        const weight = (e: Note) => e.priority + (v < 1 && stage(v) === stage(e.at) ? 20 : 0)
        return weight(b) > weight(a) ? b : a
      })
    if (this.activeEvent === n.id) return
    this.activeEvent = n.id
    const list = $('eventChoices')
    for (const button of list.querySelectorAll('button')) {
      const active = button.dataset.event === n.id
      button.setAttribute('aria-pressed', String(active))
      if (
        active &&
        (button.offsetLeft < list.scrollLeft ||
          button.offsetLeft + button.offsetWidth > list.scrollLeft + list.clientWidth)
      )
        list.scrollLeft = button.offsetLeft - 12
    }
    $('eventNote').innerHTML = '<b>' + n.data + '</b> ' + n.why
  }
  private focusAt?: Pt

  clearHint() {
    this.hover = this.pinned = undefined
    this.focusAt = undefined
    $('hint').hidden = true
    $('follow').style.visibility = 'visible'
    if (!this.frame) this.draw()
  }
  jump(v: number) {
    this.selectedEvent = ''
    this.clearHint()
    this.duration = 0
    this.progress = v
    this.draw()
  }
  private position(node: HTMLElement, p: Pt, side: number) {
    const area = $('flowArea'),
      cw = this.el.clientWidth,
      ch = this.el.clientHeight
    const x = (p[0] * cw) / W,
      y = (p[1] * ch) / this.H
    const w = node.offsetWidth,
      h = node.offsetHeight
    const left = Math.min(
      area.scrollLeft + area.clientWidth - w - 5,
      Math.max(area.scrollLeft + 5, x - w * 0.43),
    )
    let top = side > 0 ? y + 24 : y - h - 24
    if (node.id === 'follow' && this.r.last) {
      const lane = (this.H - 37) / this.r.cfg.shards,
        mid = ((36 + (this.r.last.shard + 0.5) * lane) * ch) / this.H
      const radius = (Math.min(lane, 185) * 0.5 * ch) / this.H
      const bound = side > 0 ? mid + radius + 3 : mid - radius - h - 3
      top = side > 0 ? Math.max(bound, top) : Math.min(bound, top)
    } else if (top < 0 || top + h > ch) top = side > 0 ? y - h - 24 : y + 24
    node.style.transform =
      'translate(' + Math.round(left) + 'px,' + Math.round(Math.max(2, Math.min(ch - h - 2, top))) + 'px)'
  }
  private tip(o: Region, p: Pt) {
    const node = $('hint')
    const [title, body, values] = explain(p[0], o.text, this.r.model.shards[o.id] ?? this.r.model.shards[0])
    const active = this.r.last?.shard === o.id
    const shard = this.r.model.shards[o.id]
    const stay =
      shard && o.slot !== undefined && o.slot < shard.window
        ? fifoSummary(
            this.timeline.events,
            o.id,
            o.slot,
            this.r.step - Number(active && Number(this.scrub.value) < 770),
          )
        : ''
    const why = reasons()[topic(p[0], o.text)]
    node.hidden = false
    node.classList.toggle('pinned', !!this.pinned)
    node.innerHTML =
      '<strong>' +
      title +
      '</strong><p class="why">' +
      why +
      '</p><p>' +
      body +
      '</p>' +
      (values ? '<div>' + values + '</div>' : '')
    if (stay) {
      const summary = document.createElement('p')
      summary.textContent = stay
      node.appendChild(summary)
    }
    this.position(node, p, p[1] > this.H / 2 ? -1 : 1)
    $('follow').style.visibility = 'hidden'
  }
  private follow(v: number, p: Pt) {
    const panel = $('follow')
    panel.hidden = !this.notes || v >= 1 || !this.r.last
    if (panel.hidden) return
    const i = stage(v)
    const cache = this.r.step + '-' + i
    if (this.cardKey !== cache) {
      this.cardKey = cache
      const { title, desc, rows, k } = explainStage(this.r, v)
      panel.innerHTML =
        '<div><strong>' +
        k +
        '</strong><b>' +
        title +
        '</b><small>' +
        (i + 1) +
        ' / 7</small></div><p>' +
        desc +
        '</p><table><tbody>' +
        rows.map(([k, val]) => '<tr><td>' + k + '</td><td>' + val + '</td></tr>').join('') +
        '</tbody></table>'
    }
    const area = $('flowArea')
    if (this.frame && !this.focusAt && area.scrollWidth > area.clientWidth) {
      const x = (p[0] * this.el.clientWidth) / W
      if (x < area.scrollLeft + 42 || x > area.scrollLeft + area.clientWidth - 42)
        area.scrollLeft = Math.max(0, x - area.clientWidth / 2)
    }
    this.position(panel, p, this.r.last!.shard < this.r.cfg.shards / 2 ? 1 : -1)
  }
  constructor() {
    $('eventChoices').onclick = (e) => {
      const id = (e.target as HTMLElement).closest('button')?.dataset.event
      if (id) this.selectEvent(id)
    }
    $('hint').onclick = () => this.clearHint()
    this.scrub.oninput = () => {
      const v = Number(this.scrub.value) / 1000
      this.pause()
      this.jump(v)
    }
    const pick = (e: PointerEvent) =>
      this.zones.findLast((o) => {
        const x = (e.offsetX * W) / this.el.clientWidth,
          y = (e.offsetY * this.H) / this.el.clientHeight
        return x >= o.x && x < o.x + o.w && y >= o.y && y < o.y + o.h
      })
    const point = (e: PointerEvent): Pt => [
      (e.offsetX * W) / this.el.clientWidth,
      (e.offsetY * this.H) / this.el.clientHeight,
    ]
    this.el.onpointermove = (e) => {
      if (this.pinned || e.pointerType === 'touch') return
      const o = pick(e)
      this.el.style.cursor = o ? 'help' : 'default'
      if (!o) {
        this.clearHint()
        return
      }
      this.focusAt = point(e)
      this.tip(o, this.focusAt)
      const change = o.text !== this.hover?.text || o.id !== this.hover?.id
      this.hover = o
      if (change && !this.frame) this.draw()
    }
    this.el.onpointerleave = () => {
      if (!this.pinned) this.clearHint()
    }
    this.el.onpointerup = (e) => {
      this.pause()
      const o = pick(e)
      if (!o || (this.pinned?.text === o.text && this.pinned?.id === o.id)) {
        this.clearHint()
        return
      }
      this.pinned = o
      this.focusAt = point(e)
      this.tip(o, this.focusAt)
      this.draw()
    }
    new ResizeObserver(() => this.draw()).observe(this.el)
    document.fonts.ready.then(() => this.draw())
  }
  freeze() {
    if (!this.frame) return
    this.progress = Number(this.scrub.value) / 1000
    this.duration = 0
    this.draw()
  }
  resume(ms: number) {
    this.selectedEvent = ''
    this.clearHint()
    this.duration = ms
    this.start = performance.now() - this.progress * ms
    this.draw()
  }
  render(r: Replay, ms: number) {
    this.r = r
    this.renderEvents()
    this.cardKey = ''
    this.focusAt = undefined
    $('follow').style.visibility = 'visible'
    this.pinned = this.hover = undefined
    $('hint').hidden = true
    this.start = performance.now()
    this.duration = matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : ms
    const a = r.last
    this.old = r.before
    this.progress = 1
    this.scrub.disabled = !a
    this.previousGhost = a
      ? r.events
          .slice(0, -1)
          .findLast(
            (ev) =>
              ev.shard === a.shard &&
              ev.victim &&
              !r.before?.entries.some((item) => item.key === ev.victim!.key),
          )?.victim?.key
      : undefined
    this.lastAddresses = r.model.shards.map(
      (s, id) => r.events.findLast((ev) => ev.shard === id)?.positions ?? [],
    )
    this.ghosts = r.model.shards.map(
      (s, id) =>
        r.events.findLast(
          (e) => e.shard === id && e.victim && !s.entries.some((x) => x.key === e.victim!.key),
        )?.victim?.key,
    )
    $('flowStats').innerHTML =
      '<b>' +
      r.cfg.policy.replace('WaitRank2', 'WaitRankV2') +
      '</b><span>Hotter <strong>' +
      pct(r.hits, r.step) +
      '</strong></span><span>LRU ' +
      pct(r.lruHits, r.step) +
      '</span><span class="hit">HIT ' +
      r.hits +
      '</span><span class="miss">MISS ' +
      (r.step - r.hits) +
      '</span><span>' +
      t('Вытеснено ', 'Evicted ') +
      r.evictions +
      '</span>'
    $('flowLegend').innerHTML =
      '<i style="background:' +
      amber +
      '"></i> FIFO <i style="background:' +
      blue +
      '"></i> Main 1–4 <i style="background:' +
      mint +
      '"></i> Main ≥ 5 <i style="background:' +
      purple +
      '"></i> ' +
      t('След вытеснения', 'Eviction trace')
    this.draw()
  }
  draw() {
    if (!this.r || !this.el.clientWidth) return
    const priorFrame = this.frame
    cancelAnimationFrame(this.frame)
    this.frame = 0
    const r = this.r,
      a = r.last,
      ctx = this.c
    const v =
      a && this.duration ? Math.min(1, (performance.now() - this.start) / this.duration) : this.progress
    this.scrub.value = String(Math.round(v * 1000))
    if (v < 1 && this.duration) this.frame = requestAnimationFrame(() => this.draw())
    if (v === 1 && priorFrame) {
      this.progress = 1
      this.finished()
    }
    const dpr = Math.max(1.5, devicePixelRatio),
      w = Math.round(this.el.clientWidth * dpr),
      h = Math.round(this.el.clientHeight * dpr)
    if (this.el.width !== w || this.el.height !== h) {
      this.el.width = w
      this.el.height = h
    }
    const H = (this.H = Math.max(385, Math.min(680, (W * h) / w)))
    ctx.setTransform(w / W, 0, 0, h / H, 0, 0)
    ctx.clearRect(0, 0, W, H)
    this.zones = []
    const box = (
      x: number,
      y: number,
      b: number,
      d: number,
      color: string | CanvasGradient,
      radius = 5,
      edge = '',
      size = 1,
    ) => {
      ctx.beginPath()
      ctx.roundRect(x, y, b, d, radius)
      ctx.fillStyle = color
      ctx.fill()
      if (edge) {
        ctx.lineWidth = size
        ctx.strokeStyle = edge
        ctx.stroke()
      }
    }
    const text = (
      s: string | number,
      x: number,
      y: number,
      size = 13,
      color = ink,
      max = 200,
      font = 'Plex',
      align: CanvasTextAlign = 'center',
    ) => {
      ctx.font = (font === 'Plex' ? '500 ' : '700 ') + (size + 1) + 'px ' + font + ',Manrope,Arial,sans-serif'
      ctx.textAlign = align
      ctx.textBaseline = 'middle'
      ctx.fillStyle = color
      ctx.fillText(String(s), x, y, max)
    }
    const line = (pts: Pt[], color: string, width = 1, dash: number[] = []) => {
      ctx.beginPath()
      ctx.moveTo(...pts[0])
      for (const p of pts.slice(1)) ctx.lineTo(...p)
      ctx.strokeStyle = color
      ctx.lineWidth = width
      ctx.setLineDash(dash)
      ctx.lineJoin = 'round'
      ctx.stroke()
      ctx.setLineDash([])
    }
    const glow = (p: Pt, color: string, size = 3) => {
      ctx.save()
      ctx.shadowBlur = 10
      ctx.shadowColor = color
      ctx.beginPath()
      ctx.arc(...p, size, 0, Math.PI * 2)
      ctx.fillStyle = color
      ctx.fill()
      ctx.restore()
    }
    const arrow = (x: number, y: number, color: string) => {
      line(
        [
          [x - 12, y],
          [x, y],
        ],
        color,
        1.5,
      )
      line(
        [
          [x - 5, y - 4],
          [x, y],
          [x - 5, y + 4],
        ],
        color,
        1.5,
      )
    }
    let anchor: Pt | undefined
    const token = (p: Pt, k: number, col: string) => {
      if (k === a?.key) anchor = p
      ctx.save()
      ctx.shadowBlur = 18
      ctx.shadowColor = col
      box(p[0] - 25, p[1] - 12, 50, 24, col, 7, '#ffffffbf', 1.5)
      ctx.restore()
      text(key(k), ...p, 15, '#0e1b23', 45)
    }
    const motion = (path: Pt[], lo: number, hi: number, k: number, col: string) => {
      if (v < lo || v > hi) return
      const f = fraction(v, lo, hi)
      const track = Array.from({ length: 14 }, (_, i) => along(path, ease(Math.max(0, f - (13 - i) * 0.017))))
      line(track, col + '75', 5)
      line(track, col, 1.2)
      token(along(path, ease(f)), k, col)
    }
    const shards = r.model.shards,
      dy = (H - 37) / shards.length
    const sy = (id: number) => 36 + dy * (id + 0.5)
    const source: Pt = [45, (H + 35) / 2],
      bus = 92
    const activeColor = a?.hit ? mint : amber
    const focus = this.pinned ?? this.hover
    const heading = (x: number, s: string, max: number, col = dim) => text(s, x, 18, 13, col, max, 'Manrope')
    heading(64, t('Запрос', 'Request'), 108)
    heading(153, t('Шард', 'Shard'), 76)
    heading(247, 'head[]', 92)
    heading(355, 'FIFO × ' + shards[0].window, 86, amber)
    heading(552, t('Резиденты · ключ / count', 'Main · key / count'), 265, blue)
    heading(845, 'Count-Min Sketch · ' + shards[0].size + ' × ' + shards[0].bits + 'b', 270, mint)
    const split = !!shards[0].repeated
    const histX = 1009, plotX = histX + 48, end = 1195
    const gap = 8, plotW = split ? (end - plotX - gap) / 2 : end - plotX
    const left = (group: number) => plotX + group * (plotW + gap)
    const bx = (group: number, j: number) =>
      left(group) + plotW * binOffset(j)
    if (split) {
      text(t('Интервалы · 2 × 128', 'Intervals · 2 × 128'), 1102, 9, 12, dim, 186, 'Manrope')
      text(t('0 · Старт', '0 · New'), left(0) + plotW / 2, 25, 11, blue, plotW, 'Manrope')
      text(t('1 · Повтор', '1 · Reused'), left(1) + plotW / 2, 25, 11, mint, plotW, 'Manrope')
    } else heading(1095, t('Интервалы · 128 корзин', 'Intervals · 128 bins'), 204)
    heading(1280, t('Ранг', 'Rank'), 108)
    heading(1429, t('Частоты · count', 'Count distribution'), 150, mint)
    // Backgrounds are targets too, including the labels and spaces between cells.
    this.zones.push({ x: 0, y: 0, w: W, h: H, text: '', id: a?.shard ?? 0 })

    line(
      [
        [0, 34],
        [W, 34],
      ],
      '#2b3748',
    )
    for (let i = 0; i < shards.length; i++) {
      line(
        [
          [77, source[1]],
          [bus, source[1]],
          [bus, sy(i)],
          [113, sy(i)],
        ],
        '#36485e',
        1.4,
      )
    }
    if (a) {
      const path: Pt[] = [source, [bus, source[1]], [bus, sy(a.shard)], [116, sy(a.shard)]]
      line(path, activeColor, 2)
    }
    let inputPath: Pt[] = [],
      outcome = '',
      moved: (() => void)[] = []
    for (const [id, s] of shards.entries()) {
      const e = a?.shard === id ? a : undefined
      const prev = e && this.old ? this.old : s
      const data = v < 0.77 ? prev : s
      const sketch = v < 0.48 ? prev : s
      const hist = v < 0.83 ? prev : s
      const rank = v < 0.37 ? prev : s
      const cms = (j: number) => (e?.aged && v >= 0.37 && v < 0.48 ? prev.read(j) >> 1 : sketch.read(j))
      const ageFocus = r.trace.watch === 1 && s.entries.some((entry) => entry.key === 1)
      const clock = v < 0.37 ? prev.now : s.now
      const cy = sy(id),
        lane = Math.min(185, dy - 8),
        y = cy - lane / 2,
        bottom = cy + lane / 2
      const height = lane - 16,
        top = y + 8
      const selected = focus?.id === id ? focus : undefined
      const edge = e ? activeColor : '#364354'
      const zone = (
        x: number,
        y: number,
        w: number,
        h: number,
        text: string,
        slot?: number,
        ghost?: number,
      ) => this.zones.push({ x, y, w, h, text, id, slot, ghost })
      zone(110, y, 1400, lane, 'P' + id)
      box(111, y, 1398, lane, e ? '#192732' : '#141d28', 12, e ? edge + '96' : '#293442', 1.1)
      box(112, cy - 17, 3, 34, e ? edge : '#526880', 2)
      text('P' + id, 150, cy - 17, 19, e ? edge : ink)
      text(data.entries.length + '/' + s.cap, 150, cy + 2, 12, dim)
      text('t ' + clock, 150, cy + 19, 11, dim)
      if (lane > 94) {
        text('÷2 · ' + (s.period - (clock % s.period)), 150, cy + 35, 10, e?.aged ? amber : dim, 67)
        text('fit · ' + (s.refresh - (clock % s.refresh)), 150, cy - 36, 10, e?.fit ? mint : dim, 67)
      }
      zone(
        112,
        y,
        72,
        lane,
        'P' +
          id +
          ' · now ' +
          clock +
          ' · cursor ' +
          data.cursor +
          ' · recent ' +
          (e?.fit && v >= 0.37 && v < 0.83 ? 0 : v < 0.83 ? prev.recent : s.recent) +
          ' · refresh ' +
          s.refresh +
          ' · period ' +
          s.period +
          ' · ' +
          t('до fit ', 'until fit ') +
          (s.refresh - (clock % s.refresh)) +
          ' · ' +
          t('до ÷2 ', 'until ÷2 ') +
          (s.period - (clock % s.period)),
      )
      arrow(193, cy, edge)
      // The head cells display the stored one-based pointers, with zero as null.
      const heads = data.head.length,
        bc = heads <= 8 ? 2 : Math.ceil(Math.sqrt(heads * 0.83)),
        br = Math.ceil(heads / bc)
      const hx = 200,
        bw = 94 / bc,
        bh = height / br
      const bucket = (b: number): Pt => [hx + ((b % bc) + 0.5) * bw, top + (Math.floor(b / bc) + 0.5) * bh]
      const watched = selected?.slot !== undefined ? data.entries[selected.slot] : undefined
      const head = watched ? s.bucket(watched.key) : e?.bucket
      for (let b = 0; b < heads; b++) {
        const p = bucket(b),
          on = b === head
        box(
          p[0] - bw / 2 + 1.5,
          p[1] - bh / 2 + 1.5,
          bw - 3,
          bh - 3,
          on ? '#473326' : '#202c3b',
          4,
          on ? amber : '#303f53',
        )
        if (bw > 39) {
          text(b, p[0] - bw * 0.25, p[1], 10, on ? amber : '#8596ad')
          text(data.head[b] || '–', p[0] + bw * 0.18, p[1], 13, on ? '#fff' : ink)
        } else text(data.head[b] || '–', ...p, Math.min(12, bh * 0.65), ink, bw - 4)
        zone(
          p[0] - bw / 2,
          p[1] - bh / 2,
          bw,
          bh,
          'head[' +
            b +
            '] = ' +
            data.head[b] +
            ' · ' +
            (data
              .chain(b)
              .map((i) => '#' + i + ' ' + key(data.entries[i].key))
              .join(' → ') || '∅'),
        )
      }
      arrow(312, cy, edge)
      const main = s.cap - s.window
      const nx = main <= 12 ? Math.min(4, Math.max(1, main)) : Math.ceil(Math.sqrt(main * 1.9))
      const nz = Math.max(1, Math.ceil(main / nx))
      const ww = 75,
        sw = 283 / nx,
        sh = height / nz,
        wh = height / s.window
      const slot = (i: number): Pt =>
        i < s.window
          ? [355, top + wh * (i + 0.5)]
          : [415 + ((i - s.window) % nx) * sw + sw / 2, top + (Math.floor((i - s.window) / nx) + 0.5) * sh]
      const target = selected?.slot ?? e?.slot
      const chain = watched ? data.chain(s.bucket(watched.key)) : (e?.chain ?? [])
      const competition = new Set(e?.candidates.map((c) => c.slot))
      for (let i = 0; i < s.cap; i++) {
        const win = i < s.window
        const [x, z] = slot(i),
          width = (win ? ww : sw) - 5,
          hh = Math.min(win ? 44 : 42, (win ? wh : sh) - 5)
        const a = data.entries[i],
          current = target === i
        const col = win ? amber : a?.count >= 5 ? mint : blue
        const inTransit = !!(e?.victim && v >= 0.59 && v < 0.77 && (i === e.slot || i === e.victim.slot))
        const border =
          current ||
          (selected?.group !== undefined && selected.group === a?.count) ||
          (ageFocus && a?.key === 1)
            ? '#ffffff'
            : chain.includes(i)
              ? amber
              : competition.has(i)
                ? '#e1ae67'
                : a
                  ? col + '81'
                  : win
                    ? '#8f5736'
                    : '#344357'
        const x0 = x - width / 2,
          z0 = z - hh / 2
        if (a && !inTransit) {
          const g = ctx.createLinearGradient(x0, z0, x0, z0 + hh)
          g.addColorStop(0, col + (current ? 'fa' : '4d'))
          g.addColorStop(1, col + (current ? 'c9' : '23'))
          box(x0, z0, width, hh, g, 5, border, current ? 2 : 1)
          const fs = Math.min(15, hh * 0.64)
          if (width > 48) {
            text(key(a.key), x - width * 0.12, z - 1, fs, current ? '#101926' : col, width * 0.64)
            text(a.count, x + width * 0.316, z - 1, Math.min(fs, 12), current ? '#101926' : ink, width * 0.25)
          } else text(key(a.key), x, z, fs, current ? '#101926' : col, width - 3)
          line(
            [
              [x0 + 3, z0 + hh - 2],
              [x0 + 3 + ((width - 6) * a.count) / 15, z0 + hh - 2],
            ],
            current ? '#153149' : col,
            1.7,
          )
        } else box(x0, z0, width, hh, '#101824', 4, border)
        if (win && i === data.cursor)
          line(
            [
              [x0 - 6, z - 4],
              [x0 - 2, z],
              [x0 - 6, z + 4],
            ],
            amber,
            1.7,
          )
        zone(
          x0,
          z0,
          width,
          hh,
          'P' +
            id +
            ' · #' +
            i +
            ' · ' +
            (a
              ? key(a.key) +
                ' · value ' +
                data.values[i] +
                ' · count ' +
                a.count +
                ' · last ' +
                a.last +
                ' · next ' +
                a.next +
                ' · score ' +
                fmt(data.score(i, win ? data.penalty : 0).rank)
              : '∅'),
          i,
        )
      }
      arrow(411, cy, amber)
      arrow(713, cy, edge)
      if (head !== undefined) {
        const path: Pt[] = [bucket(head), ...chain.map((i) => slot(i))]
        if (path.length > 1) {
          const points = path.map(([x, z], n): Pt => [x, z + (n ? Math.min(sh / 2 - 2, 20) : 0)])
          line(points, amber + 'a0', 1.35, [3, 4])
          points.slice(1).forEach((p) => glow(p, amber, 2))
        }
      }
      const lastGone = this.ghosts[id]
      const ghost = selected?.ghost ?? (e && v < 0.77 ? this.previousGhost : lastGone)
      const residue = ghost === undefined ? [] : s.positionsForKey(ghost)
      const pos = watched ? s.positionsForKey(watched.key) : this.lastAddresses[id]
      const x0 = 722,
        dx = 184,
        cols = Math.max(4, Math.ceil(Math.sqrt((sketch.size * dx) / Math.max(45, height - 20)) / 4) * 4)
      const cw = dx / cols,
        ch = (height - 19) / Math.ceil(sketch.size / cols)
      const cell = (j: number): Pt => [x0 + ((j % cols) + 0.5) * cw, top + (Math.floor(j / cols) + 0.5) * ch]
      const palette = ['#263548', '#27655f', '#33af94', mint]
      for (let j = 0; j < sketch.size; j++) {
        const [x, z] = cell(j),
          n = cms(j)
        if (!this.frame || this.focusAt)
          zone(
            x - cw / 2,
            z - ch / 2,
            cw,
            ch,
            'P' + id + ' · sketch[' + j + '] = ' + n + ' · byte ' + Math.floor((j * sketch.bits) / 8),
          )
        ctx.fillStyle =
          e?.aged && v >= 0.37 && v < 0.48 && prev.read(j) > n
            ? amber
            : palette[sketch.high ? Math.ceil(n / 5) : n]
        ctx.fillRect(x - cw * 0.43, z - ch * 0.43, cw * 0.84, ch * 0.84)
      }
      for (const j of residue) {
        const [x, z] = cell(j)
        box(
          x - cw / 2 - 1,
          z - ch / 2 - 1,
          cw + 2,
          ch + 2,
          'transparent',
          1,
          cms(j) ? purple : '#68577d',
          1.6,
        )
      }
      const min = ghost === undefined ? 0 : Math.min(...residue.map((j) => cms(j)))
      let trace = ghost === undefined ? '—' : '↗ ' + key(ghost) + '  ·  min ' + min
      if (ageFocus) {
        const positions = s.positionsForKey(1)
        for (const j of positions) {
          const [px, py] = cell(j)
          box(px - cw / 2 - 1, py - ch / 2 - 1, cw + 2, ch + 2, 'transparent', 1, ink, 1.5)
        }
        trace = 'K01 · CMS [' + positions.map(cms).join(' ') + ']'
      }
      text(trace, x0 + dx / 2, bottom - 12, 11, ghost === undefined ? dim : purple, dx)
      if (ageFocus) zone(x0, bottom - 22, dx, 20, trace)
      else if (ghost !== undefined)
        zone(
          x0,
          bottom - 22,
          dx,
          20,
          key(ghost) +
            ' · ' +
            t('вытеснен · ', 'evicted · ') +
            residue.map((j) => '#' + j + '=' + cms(j)).join('  '),
          undefined,
          ghost,
        )
      const hashPt = (i: number): Pt => [951, top + (height * (i + 0.5)) / 4]
      for (let i = 0; i < 4; i++) {
        const p = hashPt(i),
          j = pos[i]
        if (j !== undefined) {
          const target = cell(j)
          if (watched || e) line([[918, p[1]], target], amber + '87', 0.9)
          if (watched || e) glow(target, amber, Math.max(2.5, Math.min(4, cw * 0.55)))
          if (e && v > 0.3 && v < 0.5) glow(mid([918, p[1]], target, fraction(v, 0.3, 0.5)), ink, 3)
        }
        const hh = Math.min(23, height / 4 - 2)
        box(916, p[1] - hh / 2, 68, hh, !watched && !e ? '#1d2939' : '#382d26', 4)
        text(
          j === undefined ? 'h' + (i + 1) + '  —' : j + ' → ' + cms(j),
          ...p,
          12,
          !watched && !e ? dim : amber,
          64,
        )
      }
      zone(
        915,
        top,
        70,
        height,
        pos.length
          ? pos.map((j, i) => 'h' + (i + 1) + ' #' + j + ' = ' + cms(j)).join(' · ')
          : t('Четыре адреса запроса', 'Four request addresses'),
      )
      arrow(1002, cy, edge)
      const activeGroup = e?.group ?? 0
      const b = e?.hit && !e.skipped ? bin(e.age) : e?.victim ? bin(e.victim.age) : undefined
      const axes = ['ends', 'hits', 'partial', 'value'] as const
      const histPoint: Pt = [bx(activeGroup, (b ?? 0) + 0.5), cy]
      const h = height / axes.length
      axes.forEach((name, i) => {
        const z = top + h * i
        text(name, histX, z + h / 2, 11, dim, 46, 'Plex', 'left')
        zone(histX, z, 48, h, name)
      })
      for (let group = 0; group < (split ? 2 : 1); group++) {
        const x = left(group)
        const active = b !== undefined && group === activeGroup
        if (active && split) box(x - 2, top - 2, plotW + 4, height + 4, '#382d26', 4, amber, 1)
        const label = 'P' + id + (split ? t(' · Группа ', ' · Group ') + group : '')
        const curve = hist.history(group)
        axes.forEach((name, i) => {
          const values =
            e?.fit && v >= 0.37 && v < 0.83
              ? name === 'value'
                ? s.history(group).value
                : prev.history(group)[name].map((val) => val * 0.875)
              : curve[name]
          const max = Math.max(1e-9, ...values)
          const z = top + h * i
          const color = [blue, mint, '#ffc079', purple][i]
          box(x, z + 1, plotW, h - 2, '#0e1721', 2)
          for (let j = 0; j < 128; j++) {
            const size = ((h - 4) * values[j]) / max
            const start = bx(group, j)
            const bar = bx(group, j + 1) - start
            if (size > 0) {
              ctx.fillStyle = active && j === b ? amber : color
              ctx.fillRect(start, z + h - 2 - size, bar * 0.84, size)
            }
            if (!this.frame || this.focusAt)
              zone(
                start, z, bar, h,
                label + ' · ' + name + '[' + j + '] = ' + fmt(values[j]) +
                  ' · ' + t('возраст ', 'age ') + lower(j) + '–' + (lower(j + 1) - 1),
              )
          }
          if (active)
            line([[histPoint[0], z + 2], [histPoint[0], z + h - 2]], amber + '99', 1.2)
        })
      }
      arrow(end + 19, cy, edge)
      const stats = [
        ['q', num(rank.q)],
        ['guard', num(rank.guard)],
        ['boost', num(rank.boost)],
        [
          'sat',
          num(
            e?.fit && v >= 0.37 && v < 0.83
              ? prev.saturated * 0.875
              : e && v < 0.83
                ? prev.saturated
                : rank.saturated,
          ),
        ],
      ]
      if (s.policy === 'Adaptive') stats[1] = ['protect', rank.protect ? '1' : '0']
      stats.forEach(([k, n], i) => {
        const z = top + ((i + 0.5) * height) / 4
        text(k, 1223, z, 12, dim, 55, 'Plex', 'left')
        text(n, 1336, z, 13, e?.fit ? mint : ink, 57, 'Plex', 'right')
      })
      zone(
        1217,
        y,
        127,
        lane,
        'P' +
          id +
          ' · S ' +
          fmt(rank.concentration) +
          ' · X ' +
          fmt(rank.saturation) +
          ' · d ' +
          fmt(rank.penalty) +
          ' · q ' +
          fmt(rank.q) +
          ' · guard ' +
          fmt(rank.guard) +
          ' · boost ' +
          fmt(rank.boost),
      )
      stats.forEach(([k, n], i) =>
        zone(
          1217,
          top + (i * height) / 4,
          127,
          height / 4,
          k +
            ' = ' +
            n +
            ' · S ' +
            fmt(rank.concentration) +
            ' · X ' +
            fmt(rank.saturation) +
            ' · d ' +
            fmt(rank.penalty),
        ),
      )
      const bars = counts(data),
        maxBars = Math.max(1, ...bars)
      const stepX = 9.6,
        base = bottom - 21
      line(
        [
          [1348, y + 10],
          [1348, bottom - 10],
        ],
        '#344459',
      )
      line(
        [
          [1358, base],
          [1502, base],
        ],
        '#53677c',
      )
      for (let j = 1; j <= 15; j++) {
        const x = 1358 + (j - 1) * stepX,
          n = bars[j]
        const barH = ((height - 34) * n) / maxBars
        const active = selected?.group === j || watched?.count === j
        if (n) {
          box(x + 1, base - barH, stepX - 2, barH, active ? ink : j >= 5 ? mint : blue, 2)
          text(n, x + stepX / 2, base - barH - 8, 10, ink, stepX + 2)
        }
        if (j === 1 || j % 5 === 0) text(j, x + stepX / 2, base + 10, 10, dim, 20)
        const names = data.entries
          .filter((a) => a.count === j)
          .map((a) => key(a.key))
          .join(' ')
        this.zones.push({
          x,
          y,
          w: stepX,
          h: lane,
          id,
          group: j,
          text:
            'P' +
            id +
            ' · count ' +
            j +
            ' · ' +
            t('слотов ', 'slots ') +
            n +
            (n ? ' · ' + names.slice(0, 90) + (names.length > 90 ? '…' : '') : ''),
        })
      }
      if (e) {
        const bp = bucket(e.bucket),
          p = slot(e.slot)
        inputPath = [source, [bus, source[1]], [bus, cy], [192, cy], bp]
        const via = e.chain.map((i) => slot(i))
        const last = via.at(-1) ?? bp
        const victim = e.victim,
          old = victim ? slot(victim.slot) : undefined
        const routeY = y + 3
        const sketchPath: Pt[] = [last, [last[0], routeY], [712, routeY], [712, cy]]
        const rankPath: Pt[] = [old ?? p, [(old ?? p)[0], bottom - 4], [histPoint[0], bottom - 4], histPoint]
        if (!e.skipped && v > 0.27) line(sketchPath, activeColor + '80', 1.4, [4, 4])
        if (b !== undefined && v > 0.67) line(rankPath, '#baa8eb9c', 1.35, [4, 4])
        if (e.promoted !== undefined && old && v >= 0.55) line([p, old], mint + 'aa', 1.6, [5, 5])
        if (victim && old && v > 0.55)
          line([old, [old[0], bottom - 4], [714, bottom - 4], [736, bottom - 12]], purple + 'bc', 1.5, [3, 4])
        moved.push(() => {
          motion(inputPath, 0, 0.19, e.key, amber)
          motion([bp, ...via, ...(via.length ? [] : [bp])], 0.19, 0.32, e.key, amber)
          if (e.skipped) {
            anchor = p
            if (v > 0.32) glow(p, mint, 4)
            return
          }
          motion(sketchPath, 0.32, 0.44, e.key, activeColor)
          if (v > 0.44 && v < 0.56) {
            for (const j of e.positions) {
              glow(cell(j), mint, 4)
              line([[712, cy], cell(j)], mint + 'ad', 1.3)
            }
            token([712, cy], e.key, activeColor)
          }
          if (victim && old) {
            motion(
              [old, [old[0], bottom - 4], [714, bottom - 4], [766, bottom - 12]],
              0.59,
              0.8,
              victim.key,
              purple,
            )
            if (e.promoted !== undefined) motion([p, old], 0.59, 0.77, e.promoted, mint)
          }
          motion([[712, cy], [712, routeY], [p[0], routeY], p], 0.56, 0.77, e.key, activeColor)
          if (b !== undefined && v > 0.77 && v < 0.94)
            glow(along(rankPath, fraction(v, 0.77, 0.94)), purple, 4)
          if (v >= 0.77) anchor = b !== undefined && v < 0.91 ? along(rankPath, fraction(v, 0.77, 0.91)) : p
        })
        outcome = this.message(e, v, s)
      }
    }
    box(8, source[1] - 33, 70, 66, '#1a2736', 12, activeColor)
    text(a ? key(a.key) : '—', 45, source[1] - 10, 19, ink, 62)
    text(a ? (a.hit ? 'HIT' : 'MISS') : '—', 45, source[1] + 12, 13, activeColor)
    moved.forEach((f) => f())
    if (this.focusAt && !this.pinned) {
      const [x, y] = this.focusAt
      const o = this.zones.findLast((z) => x >= z.x && x < z.x + z.w && y >= z.y && y < z.y + z.h)
      if (o && o.text !== this.hover?.text) {
        this.hover = o
        this.tip(o, this.focusAt)
      }
    }
    this.showEvent(v)
    this.follow(v, anchor ?? source)
    const msg = outcome
    if ($('motion').textContent !== msg) $('motion').textContent = msg || t('Начало трассы', 'Start of trace')
    const foot = a?.skipped
      ? key(a.key) + ' · HIT #' + a.readNumber + t(' · Состояние модели прежнее', ' · Policy unchanged')
      : a
      ? 'P' +
        a.shard +
        ' · head[' +
        a.bucket +
        '] → ' +
        (a.chain.map((i) => '#' + i).join(' → ') || '∅') +
        '   |   CMS ' +
        (v < 0.48
          ? a.aged && v >= 0.37
            ? '÷2 · ' + a.positions.map((j) => r.before!.read(j)).join(' ') + ' → ' + a.before.join(' ')
            : a.positions.map((j) => r.before!.read(j)).join(' ')
          : a.before.join(' ') + ' → ' + a.after.join(' ') + '   |   f = ' + a.frequency)
      : ''
    if ($('flowMsg').textContent !== foot) $('flowMsg').textContent = foot
  }
  message(e: Event, v: number, s: Shard) {
    const k = key(e.key)
    if (v < 0.19) return k + ' → hash → P' + e.shard + ' → head[' + e.bucket + ']'
    if (v < 0.32)
      return (
        t('Поиск ', 'Lookup ') +
        k +
        ' · ' +
        (e.chain.map((i) => '#' + i).join(' → ') || '∅') +
        ' · ' +
        (e.hit ? 'HIT' : 'MISS')
      )
    if (e.skipped)
      return k + ' · HIT #' + e.readNumber + ' · t = ' + s.now + t(' · Без обновления CMS', ' · CMS unchanged')
    if (v < 0.44)
      return 'P' + e.shard + ' · t = ' + s.now + (e.fit ? ' · fit × 7/8' : '') + (e.aged ? ' · CMS ÷2' : '')
    if (v < 0.56)
      return (
        (e.aged ? t('Старение ÷2 · ', 'Aging ÷2 · ') : '') +
        k +
        ' · sketch [' +
        e.before.join(', ') +
        '] → [' +
        e.after.join(', ') +
        '] · f = ' +
        e.frequency
      )
    const extra = (e.fit ? ' · fit' : '') + (e.aged ? ' · sketch ÷2' : '')
    if (e.victim && v < 0.77)
      return (
        t('Вытеснение ', 'Evict ') +
        key(e.victim.key) +
        ' · score ' +
        fmt(e.victim.rank) +
        (e.promoted !== undefined ? ' · ' + key(e.promoted) + ' → Main' : '')
      )
    const removal = e.victim ? ' · ' + t('вытеснен ', 'evicted ') + key(e.victim.key) : ''
    if (e.returned)
      return (
        k +
        t(' вернулся · min ', ' returns · min ') +
        Math.min(...e.before) +
        ' → count ' +
        e.frequency +
        (e.promoted !== undefined ? ' · ' + key(e.promoted) + ' → Main' : '') +
        removal +
        extra
      )
    if (e.hit)
      return (
        k +
        ' → P' +
        e.shard +
        ' · #' +
        e.slot +
        ' · count ' +
        e.prevCount +
        ' → ' +
        s.entries[e.slot].count +
        ' · ' +
        t('возраст ', 'age ') +
        e.age +
        extra
      )
    return (
      k +
      ' → P' +
      e.shard +
      ' · #' +
      e.slot +
      (e.promoted !== undefined ? ' · ' + key(e.promoted) + ' → Main' : '') +
      removal +
      extra
    )
  }
}
