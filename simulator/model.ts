// Sequential GetIfPresent + Set on miss. Mirrors hotter/{cache,policy,history,v2}.go.
export type Policy = 'Hotter' | 'Smooth' | 'Adaptive' | 'Lite+' | 'WaitRank2'
export interface Config {
  policy: Policy
  capacity: number
  shards: number
  window: number // zero selects the Go default
  refresh: number
  period: number
  counters: number // per slot, zero selects the policy default
  seed: number
}
export const defaults: Config = {
  policy: 'Hotter',
  capacity: 48,
  shards: 4,
  window: 0,
  refresh: 0,
  period: 0,
  counters: 0,
  seed: 42,
}
const u64 = (x: bigint) => BigInt.asUintN(64, x)
export function mix(x: bigint) {
  x = u64((x ^ (x >> 30n)) * 0xbf58476d1ce4e5b9n)
  x = u64((x ^ (x >> 27n)) * 0x94d049bb133111ebn)
  return x ^ (x >> 31n)
}
const index = (x: bigint, n: number) => Number((x * BigInt(n)) >> 64n)

// PCG-DXSM and bounded draws compatible with math/rand/v2 on 64-bit Go.
export class PCG {
  state: bigint
  constructor(a: number, b: number) {
    this.state = (BigInt(a) << 64n) | BigInt(b)
  }
  next() {
    this.state = BigInt.asUintN(
      128,
      this.state * 0x2360ed051fc65da44385df649fccf645n + 0x5851f42d4c957f2d14057b7ef767814fn,
    )
    let h = this.state >> 64n
    h = u64((h ^ (h >> 32n)) * 0xda942042e4dd58b5n)
    return u64((h ^ (h >> 48n)) * (this.state | 1n))
  }
  int(n: number) {
    const m = BigInt(n)
    if (!(n & (n - 1))) return Number(this.next() & (m - 1n))
    let product = this.next() * m
    while (u64(product) < (1n << 64n) % m) product = this.next() * m
    return Number(product >> 64n)
  }
}

export function bin(t: number) {
  if (t < 4) return t
  const d = 29 - Math.clz32(t)
  return 4 * d + (t >>> d)
}
export const lower = (b: number) => (b < 4 ? b : (4 + (b % 4)) * 2 ** (Math.floor(b / 4) - 1))

export class History {
  ends: Float32Array | Float64Array
  hits: Float32Array | Float64Array
  partial: Float32Array | Float64Array
  value: Float32Array | Float64Array
  constructor(compact = false) {
    const Storage = compact ? Float32Array : Float64Array
    this.ends = new Storage(128)
    this.hits = new Storage(128)
    this.partial = new Storage(128)
    this.value = new Storage(128)
  }
  finish(age: number, hit: boolean) {
    const b = bin(age)
    this.ends[b]++
    this.partial[b] += age - lower(b) + 1
    if (hit) this.hits[b]++
  }
  fit() {
    const stack: { hits: number; time: number }[] = []
    let longer = 0
    for (let b = 127; b >= 1; b--) {
      const p = { hits: this.hits[b], time: (longer + 1) * (lower(b + 1) - lower(b)) + this.partial[b] }
      longer += this.ends[b]
      this.hits[b] *= 0.875
      this.ends[b] *= 0.875
      this.partial[b] *= 0.875
      while (stack.length) {
        const r = stack[stack.length - 1]
        if (p.hits * r.time > r.hits * p.time) break
        p.hits += r.hits
        p.time += r.time
        stack.pop()
      }
      stack.push(p)
      this.value[b] = p.hits / p.time
    }
  }
}
export interface Entry {
  key: number
  last: number
  count: number
  next: number
  group: 0 | 1
}
export interface Candidate extends Entry {
  slot: number
  age: number
  penalty: number
  rank: number
  value: number
}
export interface Event {
  key: number
  shard: number
  bucket: number
  chain: number[]
  slot: number
  hit: boolean
  skipped?: boolean
  readNumber?: number
  frequency: number
  before: number[]
  positions: number[]
  after: number[]
  group: 0 | 1 // class of the closing interval
  prevCount: number
  age: number
  candidates: Candidate[]
  victim?: Candidate
  aged: boolean
  fit: boolean
  promoted?: number
  returned?: number
  lruHit?: boolean
  firstSeen?: boolean
}
export class Shard {
  cap: number
  policy: Policy
  window: number
  refresh: number
  period: number
  rng: PCG
  entries: Entry[] = []
  values: number[] = []
  head: Uint16Array
  sketch: Uint8Array
  high?: Uint32Array
  bits: number
  hist: History
  repeated?: History
  history(group: number) {
    return group === 1 && this.repeated ? this.repeated : this.hist
  }
  incrementFor(age: number) {
    return Number(!this.repeated || age > Math.floor(this.cap / 16))
  }
  readRun = 0
  readHits: Uint32Array = new Uint32Array(0)
  now = 0
  cursor = 0
  recent = 0
  q = 0
  saturated = 0
  guard = 0
  boost = 0
  protect = false
  concentration = 0
  saturation = 0
  hash: (key: number) => bigint
  constructor(cap: number, cfg: Config, id: number, hash: (k: number) => bigint) {
    this.cap = cap
    this.policy = cfg.policy
    this.hist = new History(this.policy === 'Hotter')
    if (this.policy === 'Hotter') this.repeated = new History(true)
    this.hash = hash
    this.rng = new PCG(11 + id, cfg.seed)
    this.window = cfg.window || Math.max(1, Math.floor(cap / 100))
    this.refresh = cfg.refresh || Math.max(128, Math.floor(cap / 4))
    this.period = cfg.period || 8 * cap
    this.head = new Uint16Array(this.repeated ? 3 * cap : cap)
    this.bits = this.policy === 'WaitRank2' ? 4 : 2
    if (this.bits === 4) this.high = new Uint32Array(cap)
    const counters = cfg.counters || (this.policy === 'Smooth' ? 16 : 32)
    this.sketch = new Uint8Array((cap * counters * this.bits) / 8)
  }
  get size() {
    return (this.sketch.length * 8) / this.bits
  }
  read(j: number) {
    const b = j * this.bits
    return (this.sketch[b >> 3] >> (b & 7)) & ((1 << this.bits) - 1)
  }
  increment(j: number) {
    const b = j * this.bits
    this.sketch[b >> 3] += 1 << (b & 7)
  }
  // Match splitHistory.packet in history.go, using the just-decayed counts.
  private packet(total: number) {
    if (!this.repeated) return false
    const warm = this.now > 3 * this.cap
    const lo = warm ? bin(Math.floor(this.cap / 8)) : bin(Math.floor(this.cap / 4)) + 1
    const hi = warm ? bin(Math.floor((3 * this.cap) / 2)) : bin(this.cap)
    let first = 0, reused = 0
    for (let i = lo; i <= hi; i++) {
      first += this.hist.hits[i]
      reused += this.repeated.hits[i]
    }
    if (first <= this.cap / 32 || (!warm && total <= Math.max(8, this.cap / 16))) return false
    return first > total * 0.8 ||
      (first > total * (warm ? 1 / 16 : 1 / 4) && first + reused > total * (63 / 64))
  }
  private updateRank() {
    this.hist.fit()
    this.repeated?.fit()
    if (this.repeated || this.policy === 'Smooth' || this.policy === 'Adaptive') {
      let mass = 0,
        pairs = 0,
        total = 0
      const start = bin(this.window),
        end = bin(Math.floor(this.cap / 4))
      this.hist.hits.forEach((n, i) => {
        n += this.repeated?.hits[i] ?? 0
        total += n
        if (i > start) {
          mass += n
          if (i > end) pairs += n * n
        }
      })
      this.concentration = Math.min(1, pairs / Math.max(1, mass * mass))
      if (this.policy === 'Adaptive') {
        this.protect = 10 * pairs >= mass * mass
        if (this.protect) this.hist.value.fill(0)
      } else {
        this.saturated *= 0.875
        const s = this.concentration,
          x = (this.saturation = Math.min(1, this.saturated / Math.max(1, total)))
        let t = 1 - s
        for (let i = 0; i < 5; i++) t *= t
        const g = (1 - t) * (1 - x)
        const guard = g * g * g * g
        if (guard > 0.25 && this.packet(total)) {
          this.guard = this.boost = 0
        } else {
          this.guard = guard
          this.boost = 4 * (s * s * x + guard * (1 - guard) * (1 - s) * (1 - s))
        }
        const factor = this.repeated ? Math.fround(1 - this.guard) : 1 - this.guard
        for (let i = 0; i < 128; i++) {
          this.hist.value[i] *= factor
          if (this.repeated) this.repeated.value[i] *= factor
        }
      }
    }
    this.q = (7 * this.q + this.recent / this.refresh) / 8
    this.recent = 0
  }
  positionsForKey(k: number) {
    return this.positions(mix(this.hash(k)))
  }
  positions(h: bigint) {
    const pos = []
    for (let i = 0; i < 4; i++) {
      pos.push(index(h, this.size))
      h = u64(h * 0x9e3779b97f4a7c15n)
    }
    return pos
  }
  private observe(ev: Event) {
    this.now++
    if (!this.high && (this.now & 0x7fffffff) === 0) {
      for (const e of this.entries)
        if ((this.now - e.last) >>> 0 >= 2 ** 31) e.last = (this.now - 0x7fffffff) >>> 0
    }
    if ((ev.fit = this.now % this.refresh === 0)) this.updateRank()
    if ((ev.aged = this.now % this.period === 0)) {
      const mask = this.high ? 0x77 : 0x55
      for (let i = 0; i < this.sketch.length; i++) this.sketch[i] = (this.sketch[i] >> 1) & mask
    }
    ev.before = ev.positions.map((j) => this.read(j))
    if (this.high) {
      let f = 15
      for (const j of ev.positions) {
        if (this.read(j) < 15) this.increment(j)
        f = Math.min(f, this.read(j))
      }
      ev.frequency = f
    } else {
      let m = Math.min(...ev.before)
      if (m < 3) {
        for (const j of ev.positions) if (this.read(j) === m) this.increment(j)
        m++
      }
      ev.frequency = 2 * m - 1
    }
    ev.after = ev.positions.map((j) => this.read(j))
  }
  age(i: number) {
    const last = this.entries[i].last
    return this.high
      ? Math.min(this.now - (this.high[i] * 2 ** 32 + last), 2 ** 32 - 2)
      : (this.now - last) >>> 0
  }
  get penalty() {
    return this.high ? 1 : 0.5 + 2 * this.guard + (this.protect ? 2 : 0)
  }
  score(i: number, d = 0): Candidate {
    const e = this.entries[i],
      age = this.age(i),
      a = age + 1,
      value = this.history(e.group).value[bin(a)]
    return {
      ...e,
      slot: i,
      age,
      penalty: d,
      value,
      rank: value + (e.count - d) / (this.period + (this.q + this.boost) * a),
    }
  }
  private victim(ev: Event) {
    let best = this.score(this.cursor, this.penalty)
    ev.candidates.push(best)
    if (this.cap === this.window || (!this.high && ((this.protect && best.count <= 2) || best.rank <= 0)))
      return best
    for (let block = 0; block < (this.high ? 15 : 4); block++) {
      let j = this.window + this.rng.int(this.cap - this.window)
      const len = this.high ? 1 : Math.min(4, 15 - block * 4)
      for (let n = 0; n < len; n++) {
        const v = this.score(j)
        ev.candidates.push(v)
        if (v.rank < best.rank) best = v
        if (++j === this.cap) j = this.window
      }
    }
    return best
  }
  chain(bucket: number) {
    const path: number[] = []
    for (let j = this.head[bucket]; j; j = this.entries[j - 1].next) path.push(j - 1)
    return path
  }
  bucket(k: number) {
    return index(mix(this.hash(k)), this.head.length)
  }
  private unlink(i: number) {
    const e = this.entries[i],
      b = this.bucket(e.key)
    if (this.head[b] === i + 1) {
      this.head[b] = e.next
      return
    }
    let j = this.head[b] - 1
    while (this.entries[j].next !== i + 1) j = this.entries[j].next - 1
    this.entries[j].next = e.next
  }
  private place(i: number, b: number, e: Entry, v: number) {
    e.next = this.head[b]
    this.head[b] = i + 1
    this.entries[i] = e
    this.values[i] = v
  }
  access(key: number, shard: number, h: bigint): Event {
    const bucket = index(h, this.head.length),
      chain = this.chain(bucket)
    const slot = chain.find((i) => this.entries[i].key === key) ?? -1
    if (slot >= 0) chain.length = chain.indexOf(slot) + 1
    const ev: Event = {
      key,
      shard,
      bucket,
      chain,
      slot,
      hit: slot >= 0,
      candidates: [],
      age: 0,
      group: 0,
      prevCount: 0,
      positions: this.positions(h),
      frequency: 0,
      before: [],
      after: [],
      fit: false,
      aged: false,
    }
    // This simulator issues GetIfPresent and inserts only on misses.
    // A write-only stream could also trigger the one-in-eight branch in Go.
    if (this.repeated) {
      if (!ev.hit) {
        this.readRun = 0
      } else if (this.readRun < 2 * this.cap) {
        if (++this.readRun === 2 * this.cap) {
          if (this.readHits.length === 0) this.readHits = new Uint32Array(this.cap)
          else this.readHits.fill(0)
        }
      } else {
        const n = (this.readHits[slot] = (this.readHits[slot] + 1) >>> 0)
        ev.readNumber = n
        if (n > 2 && (n - 2) % 16 !== 0) {
          ev.skipped = true
          ev.positions = []
          ev.age = this.age(slot)
          ev.prevCount = this.entries[slot].count
          ev.group = this.entries[slot].group
          return ev
        }
      }
    }
    this.observe(ev)
    if (ev.hit) {
      const e = this.entries[slot]
      ev.age = this.age(slot)
      ev.prevCount = e.count
      ev.group = e.group
      this.history(e.group).finish(ev.age, true)
      this.recent++
      if ((this.repeated || this.policy === 'Smooth') && e.count === 15) this.saturated++
      e.count = Math.min(15, Math.max(ev.frequency, e.count + this.incrementFor(ev.age)))
      if (this.repeated && ev.age > Math.max(1, Math.floor(this.window / 4))) e.group = 1
      e.last = this.now >>> 0
    } else {
      ev.slot = this.entries.length
      if (ev.slot === this.cap) {
        const j = (ev.victim = this.victim(ev)).slot
        ev.group = ev.victim.group
        this.history(ev.group).finish(this.age(j), false)
        this.unlink(j)
        const i = (ev.slot = this.cursor)
        if (i !== j) {
          this.unlink(i)
          const entrant = this.entries[i]
          ev.promoted = entrant.key
          this.place(j, this.bucket(entrant.key), entrant, this.values[i])
          if (this.high) this.high[j] = this.high[i]
        }
        this.cursor = (i + 1) % this.window
      }
      this.place(ev.slot, bucket, { key, last: this.now >>> 0, count: ev.frequency, next: 0, group: 0 }, key)
    }
    if (this.high) this.high[ev.slot] = Math.floor(this.now / 2 ** 32)
    return ev
  }
}
export class Hotter {
  shards: Shard[]
  hash: (key: number) => bigint
  constructor(cfg: Config, hash?: (key: number) => bigint) {
    if (
      cfg.shards < 1 ||
      cfg.capacity < cfg.shards ||
      Math.ceil(cfg.capacity / cfg.shards) > 65535 ||
      cfg.window > Math.floor(cfg.capacity / cfg.shards) ||
      !Number.isInteger(cfg.counters / 4) ||
      cfg.counters < 0
    )
      throw Error('Некорректные параметры кэша')
    const salt = new PCG(11, cfg.seed).next()
    this.hash = hash ?? ((key) => mix(u64(BigInt(key) + salt)))
    this.shards = Array.from(
      { length: cfg.shards },
      (_, id) =>
        new Shard(
          Math.floor(cfg.capacity / cfg.shards) + Number(id < cfg.capacity % cfg.shards),
          cfg,
          id,
          this.hash,
        ),
    )
  }
  route(k: number) {
    return index(this.hash(k), this.shards.length)
  }
  access(key: number) {
    const h = this.hash(key),
      id = index(h, this.shards.length)
    return this.shards[id].access(key, id, mix(h))
  }
}
