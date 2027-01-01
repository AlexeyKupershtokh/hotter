import { readFileSync } from 'node:fs'
import { createHash } from 'node:crypto'
import assert from 'node:assert/strict'
import { defaults, Hotter, mix, PCG, type Policy } from './model.ts'

// Replay the exact input and injected hash/RNG in ../equivalence_test.go.
for (const line of readFileSync('../testdata/streams.txt', 'utf8').trim().split(/\r?\n/)) {
  const [name, size, expected] = line.split(' ')
  const policy = name as Policy,
    capacity = Number(size)
  const seed = new PCG(11, 91).next()
  const model = new Hotter({ ...defaults, capacity, shards: 1, policy }, (k) =>
    BigInt.asUintN(64, BigInt(k) + seed),
  )
  const bytesPerSlot = policy === 'Smooth' ? 4 : policy === 'WaitRank2' ? 16 : 8
  assert.equal(model.shards[0].sketch.length, capacity * bytesPerSlot)
  assert.ok(model.shards[0].head instanceof Uint16Array)
  assert.equal(model.shards[0].head.length, capacity * (policy === 'Hotter' ? 3 : 1))
  const r = new PCG(1234, 567)
  const bytes = new Uint8Array(150000)
  for (let i = 0; i < bytes.length; i++) {
    let k = r.int(3 * capacity)
    if (i % 5 === 0) k %= Math.floor(capacity / 4) + 1
    if ((policy === 'Adaptive' || policy === 'Smooth' || policy === 'Hotter') && i >= 50000 && i < 100000)
      k = i % (capacity + Math.floor(capacity / 2))
    bytes[i] = Number(model.access(k).hit)
  }
  const actual = createHash('sha256').update(bytes).digest('hex')
  assert.equal(actual, expected, line)
  console.log('OK', name, capacity)
}

import { generate, Replay, scenarios, type Scenario } from './traces.ts'
import { lessons } from './lessons.ts'
import { detail } from './detail.ts'

assert.throws(() => new Hotter({ ...defaults, capacity: 65536, shards: 1 }))
const lazy = new Hotter({ ...defaults, capacity: 4, shards: 1 })
lazy.access(1)
for (let i = 0; i < 7; i++) lazy.access(1)
assert.equal(lazy.shards[0].readHits.length, 0)
lazy.access(1)
assert.equal(lazy.shards[0].readHits.length, 4)

// Same seed, hash and two-pass batches as TestHotterBatches in Go.
const packets = new Hotter({ ...defaults, capacity: 1024, shards: 1 }, k => mix(BigInt(k + 1)))
let packetHits = 0
for (let i = 0; i < 2 * 768 * 24; i++) {
  const key = Math.floor(i / (2 * 768)) * 768 + (i % 768)
  if (packets.access(key).hit) packetHits++
}
assert.equal(packetHits, 18391)

const cfgHotter = { ...defaults, capacity: 1600, shards: 1 }
const keys = [1, 1, 1]
for (const gap of [4, 5, 1, 100, 101]) keys.push(...Array(gap - 1).fill(2), 1)
const repeated = new Replay(cfgHotter, generate('custom', cfgHotter, keys))
const first = repeated.seek(7).model.shards[0]
assert.equal(first.entries[0].group, 0)
assert.equal(first.entries[0].count, 5)
assert.equal(repeated.seek(12).last?.group, 0)
assert.equal(first.entries[0].group, 1)
assert.equal(repeated.seek(13).last?.group, 1)
assert.equal(repeated.before?.repeated?.hits[1], 0)
assert.equal(first.repeated?.hits[1], 1)
assert.equal(repeated.seek(113).model.shards[0].entries[0].count, 5)
assert.equal(repeated.seek(214).model.shards[0].entries[0].count, 6)

for (const [step, active] of [[12, 0], [13, 1]]) {
  repeated.seek(step)
  const html = detail(repeated, 0, 2, repeated)
  assert.equal(html.match(/class="hitPlot[ "]/g)?.length, 2)
  assert.equal(html.match(/class="hitPlot receiving"/g)?.length, 1)
  assert.equal(html.match(/<table>/g)?.length, 2)
  assert.ok(html.includes(`data-history="${active}" class="hitPlot receiving"`))
}
const single = new Replay({ ...cfgHotter, policy: 'Smooth' }, repeated.trace).seek(13)
const singleHtml = detail(single, 0, 2, single)
assert.equal(singleHtml.match(/<table>/g)?.length, 1)
assert.ok(!singleHtml.includes('hitPlot'))

const memory = new Replay(defaults, generate('memory', defaults, []))
memory.seek(13)
assert.equal(memory.last?.victim?.key, 1)
const partition = memory.model.shards[memory.model.route(1)]
assert.ok(!partition.entries.some((e) => e.key === 1))
const residue = partition.positionsForKey(1).map((i) => partition.read(i))
memory.seek(14)
assert.deepEqual(memory.last?.before, residue)
assert.equal(memory.last?.returned, 13)
assert.equal(memory.last?.frequency, 3)
assert.equal(memory.last?.hit, false)
assert.equal(memory.seek(15).last?.hit, true)

for (const kind of Object.keys(scenarios) as Scenario[]) {
  for (const cfg of [
    defaults,
    { ...defaults, capacity: 8, shards: 4, counters: 4, window: 2, refresh: 8, period: 8 },
    { ...defaults, capacity: 24, shards: 2, counters: 8, window: 3, policy: 'WaitRank2' as Policy },
  ]) {
    const trace = generate(kind, cfg, [0, 4, 1, 1, 0, 9999])
    const steps = lessons(kind, cfg, trace)
    assert.equal(steps[0].step, 1)
    assert.equal(steps.at(-1)?.step, trace.keys.length)
    const r = new Replay(cfg, trace).seek(trace.keys.length)
    const original = r.events.slice()
    assert.equal(
      r.model.shards.reduce((acc, p) => acc + p.now, 0),
      r.events.filter((e) => !e.skipped).length,
    )
    assert.equal(r.hits + r.evictions + r.model.shards.reduce((acc, p) => acc + p.entries.length, 0), r.step)
    for (const [id, s] of r.model.shards.entries()) {
      const indices = new Set<number>()
      for (let b = 0; b < s.head.length; b++) {
        for (const i of s.chain(b)) {
          assert.ok(!indices.has(i))
          indices.add(i)
          const k = s.entries[i].key
          assert.equal(r.model.route(k), id)
          assert.equal(s.bucket(k), b)
          assert.equal(s.values[i], k)
        }
      }
      assert.equal(indices.size, s.entries.length)
      assert.ok(s.entries.length <= s.cap)
    }
    r.seek(1).seek(trace.keys.length)
    assert.deepEqual(r.events, original)
  }
}
console.log('OK scenarios, guided steps, sketch memory, partition chains, rewind')

import { counts, explainStage, stops } from './teaching.ts'
const ages = (kind: Scenario) => new Replay(defaults, generate(kind, defaults, [1, 2, 1]))
const tick = (r: Replay, n: number) => r.seek(r.trace.policySteps![n])
const shared = new Replay({ ...defaults, capacity: 8, shards: 1 }, {
  keys: [1, 2, ...Array(16).fill(1), ...Array(34).fill([1, 2]).flat(), 3, 1], phases: [],
})
for (let n = 1; n <= 34; n++) {
  for (const offset of [1, 2]) {
    shared.seek(18 + 2 * (n - 1) + offset)
    assert.equal(shared.last!.readNumber, n)
    assert.equal(!!shared.last!.skipped, ![1, 2, 18, 34].includes(n))
  }
}
assert.equal(shared.model.shards[0].now, 26)
assert.equal(shared.seek(88).last!.readNumber, undefined)
assert.equal(shared.model.shards[0].now, 28)
const sketchAges = ages('cmsAge')
for (const [n, min] of [
  [95, 3],
  [96, 1],
  [192, 0],
]) {
  const s = tick(sketchAges, n).model.shards[sketchAges.model.route(1)]
  assert.equal(Math.min(...s.positionsForKey(1).map((i) => s.read(i))), min)
  assert.equal(s.entries.find((x) => x.key === 1)!.count, 5)
  assert.equal(
    counts(s).reduce((a, b) => a + b),
    s.entries.length,
  )
}
assert.ok(tick(sketchAges, 193).last!.hit)
const decay = ages('decay')
for (const step of [128, 256, 384]) {
  const s = tick(decay, step).model.shards[decay.last!.shard],
    before = decay.before!
  for (const series of ['ends', 'hits', 'partial'] as const)
    assert.equal(s.hist[series][1], before.hist[series][1] * 0.875)
  assert.equal(s.q, (7 * before.q + before.recent / s.refresh) / 8)
  assert.equal(s.saturated, before.saturated * 0.875 + Number(decay.last!.prevCount === 15))
}
const ranks = ages('rankAge')
const scores = [131, 193, 255].map((step) => {
  const s = tick(ranks, step).model.shards[ranks.last!.shard]
  return s.score(s.entries.findIndex((e) => e.key === 1))
})
assert.deepEqual(
  scores.map((x) => x.count),
  [5, 5, 5],
)
assert.ok(scores[0].rank > scores[1].rank && scores[1].rank > scores[2].rank)
for (const kind of Object.keys(scenarios) as Scenario[]) {
  const r = ages(kind)
  for (const item of lessons(kind, defaults, r.trace)) {
    r.seek(item.step)
    for (const [i, v] of stops.entries()) {
      const card = explainStage(r, v)
      assert.equal(card.n, i)
      assert.doesNotMatch(JSON.stringify(card), /NaN|undefined|Infinity/)
    }
  }
}
console.log('OK CMS halving, history decay, age-based rank and per-stage tables')

import { windowStay } from './teaching.ts'
const hot = ages('hot')
hot.seek(hot.trace.keys.length)
assert.deepEqual(windowStay(hot.events, 2, 0, 595), {
  since: 592,
  until: undefined,
  hits: 46,
  other: 127,
  localInserts: 0,
})
assert.equal(windowStay(hot.events, 1, 0, 595)?.until, 605)
console.log('OK FIFO residence and promotion')

import { requestEvents } from './events.ts'
import { families, selectFamilies, key } from './text.ts'
import { catalog, reasons } from './purpose.ts'
const note = (replay: Replay, id: string) => requestEvents(replay).find((n) => n.id === id)
shared.seek(23)
assert.equal(shared.last!.skipped, true)
assert.match(note(shared, 'sample')!.data, /#3 · t = 22/)
assert.equal(note(shared, 'cms'), undefined)
for (const v of stops) {
  assert.doesNotMatch(JSON.stringify(explainStage(shared, v)), /NaN|undefined|Infinity/)
}
assert.equal(note(tick(ages('cmsAge'), 96), 'halve')?.data, 'K01 [3 3 3 3] → [1 1 1 1]')
assert.match(note(tick(ages('cmsAge'), 96), 'cms')!.data, /1 1 1 1 → 2 2 2 2/)
assert.equal(note(tick(ages('decay'), 128), 'decay')?.data, 'hits[1] 126 → 110.25')
assert.ok(note(ages('memory').seek(14), 'return'))
assert.ok(note(tick(ages('rankAge'), 193), 'age'))
const both = new Replay(
  { ...defaults, policy: 'Smooth', shards: 1, refresh: 32, period: 32 },
  { keys: Array(32).fill(1), phases: [] },
).seek(32)
for (const id of ['decay', 'halve', 'q', 'guard', 'fit', 'sat', 'sat-hit', 'interval'])
  assert.ok(note(both, id), id)
const s = both.model.shards[0]
// CMS starts count at 1, 3, 5. It reaches 15 at step 13, so steps 14 through 31 contribute 18.
assert.equal(note(both, 'sat')!.data, 'sat 18 → 15.75')
assert.equal(note(both, 'sat-hit')!.data, 'sat 15.75 → 16.75')
assert.equal(s.saturated, 16.75)
assert.equal(s.hist.hits[1], 30 * 0.875 + 1)
assert.equal(note(both, 'decay')!.data, 'hits[1] 30 → 26.25')
assert.equal(catalog(s).length, Object.keys(reasons()).length + 4)
for (const row of catalog(s)) assert.ok(row.every(Boolean))
for (const kind of Object.keys(scenarios) as Scenario[]) {
  const { prefix, legend } = families(kind, defaults.capacity)
  const replay = ages(kind)
  for (const k of replay.trace.keys) assert.ok(legend.some(([letter]) => letter === prefix(k)))
  for (const { step } of lessons(kind, defaults, replay.trace)) {
    const notes = requestEvents(replay.seek(step))
    assert.ok(notes.length > 0)
    assert.doesNotMatch(JSON.stringify(notes), /NaN|undefined|Infinity/)
  }
}
selectFamilies('scan', 48)
assert.deepEqual([key(1), key(16), key(49)], ['H01', 'H16', 'B49'])
selectFamilies('hot', 48)
assert.deepEqual([key(1), key(17)], ['H01', 'R17'])
selectFamilies('change', 48)
assert.deepEqual([key(1), key(49)], ['A01', 'B49'])
console.log('OK event boundaries, purpose guide and key families')
