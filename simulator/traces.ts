import { Hotter, PCG, type Config, type Event, type Shard } from './model.ts'

export const scenarios = {
  hot: [
    'Горячие ключи',
    'Частые повторы повышают счётчик слота. После прогрева редкие запросы конкурируют с горячим набором.',
  ],
  memory: [
    'Возврат после вытеснения',
    'Проследите путь K01. При возврате будет промах, но сохранившиеся счётчики могут дать ключу более высокий старт.',
  ],
  scan: [
    'Одноразовый перебор',
    'После прогрева идёт длинный проход без повторов. Сравните, сколько горячих ключей переживёт его в Hotter и LRU.',
  ],
  cycle: [
    'Цикл больше кэша',
    'Повторяем набор в 1,5 раза больше кэша. LRU теряет ключи к следующему кругу. Hotter может удержать часть набора.',
  ],
  change: [
    'Смена нагрузки',
    'Горячий набор полностью меняется. Высокие счётчики прежних лидеров могут замедлить перестройку.',
  ],
  random: [
    'Случайные ключи',
    'Все ключи равновероятны. Прошлая частота слабо предсказывает следующий запрос.',
  ],
  skew: [
    'Перекос партиций',
    'Все ключи направляются в P0. В этой партиции уже возможны вытеснения, пока другие ещё пусты. Для сравнения выберите одну партицию.',
  ],
  collision: [
    'Коллизии счётчиков',
    'Новые ключи иногда наследуют чужую частоту. Для заметного эффекта здесь много уникальных запросов. Попробуйте сократить скетч.',
  ],
  cmsAge: [
    'Старение CMS',
    'Разогреем K01 и отложим его. Запросы к другому ключу той же партиции доведут скетч до двух делений.',
  ],
  decay: [
    'Затухание истории',
    'После серии повторов K01 перейдём к чередованию двух ключей. Проследим, как уменьшается вклад старых коротких интервалов.',
  ],
  rankAge: [
    'Возраст и ранг',
    'После первого пересчёта оставим K01 в кэше без обращений. Сравним его частотную часть ранга и итоговый ранг в разном возрасте.',
  ],
  custom: ['Своя трасса', 'Ключи обрабатываются слева направо. Каждый промах сразу вызывает вставку.'],
}
export type Scenario = keyof typeof scenarios
export interface Trace {
  policySteps?: number[]
  watch?: number
  keys: number[]
  phases: [number, string][]
}
export function generate(kind: Scenario, cfg: Config, custom: number[]): Trace {
  const c = cfg.capacity,
    r = new PCG(1234, cfg.seed),
    cache = new Hotter(cfg)
  const keys: number[] = [],
    phases: [number, string][] = []
  // In lessons about aging, land on the same policy ticks even when
  // intervening reads return their values without moving the model clock.
  const policySteps = ['cmsAge', 'decay', 'rankAge'].includes(kind) ? [0] : undefined
  const part = (name: string, n: number, gen: (i: number) => number) => {
    phases.push([keys.length + 1, name])
    for (let i = 0; i < n; i++) {
      const key = gen(i)
      do {
        keys.push(key)
      } while (policySteps && cache.access(key).skipped)
      policySteps?.push(keys.length)
    }
  }
  const core = Math.floor(c / 3)
  if (kind === 'cmsAge' || kind === 'decay' || kind === 'rankAge') {
    // Stay on one local clock. The distractor never touches K01's four counters.
    const id = cache.route(1),
      s = cache.shards[id],
      pos = s.positionsForKey(1)
    let other = 2
    while (cache.route(other) !== id || s.positionsForKey(other).some((j) => pos.includes(j))) other++
    if (kind === 'cmsAge') {
      part('Разогрев K01', 3, () => 1)
      part('Ожидание', s.period - 4, () => other)
      part('Первое деление', s.period, () => other)
      part('Второе деление', 1, () => other)
      part('Возврат K01', 1, () => 1)
    } else if (kind === 'decay') {
      part('Короткие интервалы', s.refresh - 1, () => 1)
      part('Чередование', s.refresh * 2 + 1, (i) => (i % 2 ? 1 : other))
    } else {
      part('Прогрев', s.refresh, () => other)
      part('Разогрев K01', 3, () => 1)
      part('Ожидание', s.refresh - 4, () => other)
      part('Возврат K01', 1, () => 1)
    }
  } else if (kind === 'hot') {
    part('Прогрев', c, (i) => i + 1)
    part('Горячее ядро', c * 15, () => (r.int(10) < 8 ? 1 + r.int(core) : 1 + core + r.int(2 * c)))
  } else if (kind === 'random') part('Равномерный поток', c * 16, () => 1 + r.int(3 * c))
  else if (kind === 'cycle') {
    for (let j = 1; j <= 12; j++) part('Круг ' + j, Math.ceil(c * 1.5), (i) => i + 1)
  } else if (kind === 'change') {
    part('Набор A', c * 6, () => 1 + r.int(Math.floor(0.8 * c)))
    part('Набор B', c * 8, () => c + 1 + r.int(Math.floor(0.8 * c)))
  } else if (kind === 'scan') {
    part('Прогрев', c * 4, (i) => (i % core) + 1)
    part('Перебор', c * 3, (i) => c + i + 1)
    part('Возврат к ядру', c * 3, (i) => (i % core) + 1)
  } else if (kind === 'skew') {
    const set: number[] = []
    for (let k = 1; set.length < c; k++) if (cache.route(k) === 0) set.push(k)
    part('Только P0', c * 10, (i) => set[i % c])
  } else if (kind === 'collision') {
    part('Уникальные ключи', c * 18, (i) => i + 1)
  } else if (kind === 'memory') {
    const id = cache.route(1),
      s = cache.shards[id]
    const set: number[] = []
    for (let k = 2; set.length < s.cap + s.window - 1; k++) if (cache.route(k) === id) set.push(k)
    // K01 enters the first window position and gets evicted on its first contest.
    part('Заполнение P' + id, s.cap, (i) => (i ? set[i - 1] : 1))
    part('Конкурс за место', s.window, (i) => set[s.cap - 1 + i])
    part('Возврат K01', 2, () => 1)
    part('Повторные обращения', 3 * s.cap, (i) => (i % 4 === 0 ? 1 : set[r.int(set.length)]))
  } else part('Своя трасса', custom.length, (i) => custom[i])
  return { keys, phases, policySteps, watch: kind === 'cmsAge' || kind === 'rankAge' ? 1 : undefined }
}

// The exact eviction log and global LRU are observers only. Neither feeds back into Hotter.
export class Replay {
  model: Hotter
  cfg: Config
  trace: Trace
  events: Event[] = []
  before?: Shard
  hits = 0
  evictions = 0
  returns = 0
  lruHits = 0
  private evicted = new Map<number, number>()
  private seen = new Set<number>()
  private lru = new Set<number>()
  constructor(cfg: Config, trace: Trace) {
    this.cfg = cfg
    this.trace = trace
    this.model = new Hotter(cfg)
  }
  get step() {
    return this.events.length
  }
  get last() {
    return this.events.at(-1)
  }
  seek(step: number) {
    if (step < this.step) Object.assign(this, new Replay(this.cfg, this.trace))
    while (this.step < Math.min(step, this.trace.keys.length)) {
      const k = this.trace.keys[this.step]
      if (this.step + 1 === Math.min(step, this.trace.keys.length)) {
        const s = this.model.shards[this.model.route(k)]
        // A read-only snapshot for substeps. Never use it to advance the model.
        this.before = Object.assign(Object.create(Object.getPrototypeOf(s)), s, {
          entries: s.entries.map((e) => ({ ...e })),
          values: s.values.slice(),
          high: s.high?.slice(),
          head: s.head.slice(),
          sketch: s.sketch.slice(),
          readHits: s.readHits.slice(),
          hist: structuredClone(s.hist),
          repeated: structuredClone(s.repeated),
        })
      }
      const e = this.model.access(k)
      e.firstSeen = !this.seen.has(k)
      this.seen.add(k)
      if (e.hit) this.hits++
      else if (this.evicted.has(k)) {
        this.returns++
        e.returned = this.evicted.get(k)
        this.evicted.delete(k)
      }
      if (e.victim) {
        this.evictions++
        this.evicted.set(e.victim.key, this.step + 1)
      }
      if ((e.lruHit = this.lru.delete(k))) this.lruHits++
      this.lru.add(k)
      if (this.lru.size > this.cfg.capacity) this.lru.delete(this.lru.values().next().value!)
      this.events.push(e)
    }
    return this
  }
}
export function moments(all: Replay) {
  const { trace } = all
  const map = new Map<number, string>(trace.phases.slice(1))
  const mark = (label: string, test: (e: Event) => boolean) => {
    const i = all.events.findIndex(test) + 1
    if (i) map.set(i, map.has(i) ? map.get(i) + ' · ' + label : label)
  }
  mark('Первое вытеснение', (e) => !!e.victim)
  mark('Переход в основную область', (e) => e.promoted !== undefined)
  mark('Деление счётчиков', (e) => e.aged)
  mark('Пересчёт модели', (e) => e.fit)
  mark('Предел count', (e) => e.hit && !e.skipped && e.prevCount === 15)
  mark('Два вида старения', (e) => e.fit && e.aged)
  mark('Ложная частота', (e) => !!e.firstSeen && Math.min(...e.before) > 0)
  mark('Возврат со следом', (e) => !!e.returned && Math.min(...e.before) > 0)
  mark('Преимущество Hotter', (e) => e.hit && !e.lruHit)
  mark('Преимущество LRU', (e) => !e.hit && !!e.lruHit)
  return [...map].sort((a, b) => a[0] - b[0])
}
