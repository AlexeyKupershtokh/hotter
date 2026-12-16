import { Replay, type Scenario, type Trace } from './traces.ts'
import type { Config, Event } from './model.ts'
import { description, key, t, pct, fmt } from './text.ts'

export function lessons(kind: Scenario, cfg: Config, trace: Trace) {
  const total = trace.keys.length,
    full = new Replay(cfg, trace).seek(total)
  const c = cfg.capacity,
    events = full.events
  const first = (test: (e: Event, i: number) => boolean) => events.findIndex(test) + 1
  const atTick = (n: number) => trace.policySteps?.[n] ?? n
  const get = (step: number) => new Replay(cfg, trace).seek(step)
  const out: { step: number; text: string; tab: number }[] = []
  function add(step: number, text: string, tab = 0) {
    if (step < 1 || step > total) return
    if (out.at(-1)?.step === step) out.at(-1)!.text += ' ' + text
    else out.push({ step, text, tab })
  }
  function compare(start: number, end: number) {
    const slice = events.slice(start - 1, end)
    const h = slice.filter((e) => e.hit).length,
      l = slice.filter((e) => e.lruHit).length
    return (
      t('Шаги ', 'Steps ') +
      start +
      '–' +
      end +
      t('. Попадания Hotter ', '. Hotter hits ') +
      h +
      '/' +
      slice.length +
      ', LRU ' +
      l +
      '/' +
      slice.length +
      '.'
    )
  }
  const evict = first((e) => !!e.victim)
  add(1, description(kind)[1])
  switch (kind) {
    case 'hot': {
      const hot = first(
        (e) =>
          e.hit && !e.skipped &&
          e.slot >= full.model.shards[e.shard].window &&
          e.prevCount < 5 &&
          Math.max(e.prevCount + full.model.shards[e.shard].incrementFor(e.age), e.frequency) >= 5,
      )
      if (hot) {
        const e = events[hot - 1]
        add(
          hot,
          key(e.key) +
            t(
              ' стал горячим. Бирюзовый цвет отмечает count ≥ 5 в основной области. Это порог визуализации.',
              ' became hot. Teal marks count ≥ 5 in the main region. This threshold is for display only.',
            ),
          1,
        )
      }
      const move = first((e) => e.promoted !== undefined)
      if (move) {
        const e = events[move - 1]
        add(
          move,
          t('Из окна переходит ', 'The window promotes ') +
            key(e.promoted!) +
            t('. Он обошёл по рангу ', '. It outranked ') +
            key(e.victim!.key) +
            t('. Новый ключ занимает место в окне.', '. The incoming key takes the window slot.'),
          3,
        )
      }
      const fit = first((e) => e.fit)
      if (fit)
        add(
          fit,
          t(
            'Партиция обновила ранги по интервалам до повторов. В истории видно, на каком возрасте ключи давали попадания.',
            'The partition fitted new ranks from reuse intervals. History shows the ages that yielded hits.',
          ),
          2,
        )
      break
    }
    case 'memory': {
      const gone = first((e) => e.victim?.key === 1)
      if (gone)
        add(
          gone,
          t(
            'K01 вытеснен. В массиве записей его больше нет. Удаление не обнуляет четыре общих счётчика.',
            'K01 is gone from the entries array. Eviction leaves its four shared counters intact.',
          ),
          3,
        )
      const back = first((e) => e.key === 1 && !!e.returned)
      if (back) {
        const e = events[back - 1],
          m = Math.min(...e.before)
        add(
          back,
          t(
            'K01 вернулся. Это промах. До обновления минимум был ',
            'K01 is back. This is a miss. The previous minimum was ',
          ) +
            m +
            t(', начальный count теперь ', ', initial count is now ') +
            e.frequency +
            (m
              ? t('. Скетч хранит приблизительную частоту.', '. The sketch retains approximate frequency.')
              : t(
                  '. След уже исчез. Проверьте период старения.',
                  '. The evidence is gone. Check the aging period.',
                )),
          1,
        )
        add(
          back + 1,
          t(
            'Теперь K01 в слоте. Обращение стало попаданием и закрыло интервал длиной 1.',
            'K01 now has a slot. This access hits and completes an interval of length 1.',
          ),
          2,
        )
      } else
        add(
          trace.phases[2][0],
          t(
            'В этой конфигурации K01 удержался. Восстановите настройки по умолчанию для примера с вытеснением.',
            'K01 survived with these settings. Restore defaults for an eviction example.',
          ),
        )
      break
    }
    case 'scan': {
      const n = Math.floor(c / 3)
      for (const step of [4 * c, 7 * c]) {
        const left = get(step)
          .model.shards.flatMap((s) => s.entries)
          .filter((e) => e.key <= n).length
        add(
          step,
          (step === 4 * c
            ? t('Прогрев окончен. ', 'Warm-up is over. ')
            : t(
                'Перебор окончен. LRU уже заменил весь набор. ',
                'Scan complete. LRU has replaced the whole set. ',
              )) +
            t('В Hotter ключей ядра осталось ', 'Hot keys still in Hotter ') +
            left +
            '/' +
            n +
            '.',
        )
      }
      add(
        7 * c + n,
        t('Первый круг после перебора. ', 'First lap after the scan. ') + compare(7 * c + 1, 7 * c + n),
        4,
      )
      break
    }
    case 'cycle': {
      const n = Math.ceil(1.5 * c)
      add(
        n + 1,
        t(
          'Второй круг. Между повторами больше уникальных ключей, чем мест в LRU.',
          'Second lap. More distinct keys separate repeats than LRU can hold.',
        ),
        1,
      )
      add(
        2 * n,
        compare(n + 1, n * 2) +
          t(
            ' Удержанные резиденты могут пережить целый круг.',
            ' Retained residents can survive a full lap.',
          ),
        2,
      )
      break
    }
    case 'change': {
      add(
        6 * c + 1,
        t(
          'Первый ключ набора B. После прогрева старые ключи A всё ещё занимают слоты.',
          'First key from set B. Warmed-up keys from A still occupy slots.',
        ),
      )
      const n = get(7 * c)
        .model.shards.flatMap((s) => s.entries)
        .filter((e) => e.key <= c).length
      add(
        7 * c,
        t('В кэше осталось ключей A — ', 'Remaining A keys in cache — ') +
          n +
          '. ' +
          compare(6 * c + 1, 7 * c),
        0,
      )
      add(
        total,
        t('Проверьте, догнал ли Hotter LRU в конце. ', 'Did Hotter catch up at the end? ') +
          compare(total - c + 1, total),
        4,
      )
      break
    }
    case 'random': {
      if (evict)
        add(
          evict,
          t(
            'Первое вытеснение. Все ключи равновероятны, поэтому большой count не даёт преимущества в следующем запросе.',
            'First eviction. A large count gives no advantage on the next independent draw.',
          ),
          3,
        )
      add(
        total,
        t(
          'Ёмкость равна трети набора. У полного кэша ожидается около 33% попаданий. Получилось ',
          'Capacity is one third of the set. Expect about 33% hits once full. Observed ',
        ) +
          pct(full.hits, total) +
          '.',
        4,
      )
      break
    }
    case 'skew': {
      if (evict)
        add(
          evict,
          t('P0 уже вытесняет ключ при заполнении всего кэша на ', 'P0 starts evicting at total occupancy ') +
            pct(full.model.shards[0].cap, c) +
            t('. Соседние партиции не делятся местом.', '. Partitions cannot borrow space.'),
        )
      else
        add(
          c,
          t(
            'Единственная партиция вместила весь набор. Повторите с четырьмя партициями.',
            'One partition fits the entire set. Try again with four.',
          ),
        )
      add(
        2 * c,
        compare(c + 1, 2 * c) + t(' У LRU одно общее пространство.', ' LRU shares one global pool.'),
        4,
      )
      break
    }
    case 'collision': {
      const i = first((e) => Math.min(...e.before) > 0)
      if (i)
        add(
          i,
          key(events[i - 1].key) +
            t(
              ' встретился впервые, но все четыре позиции уже ненулевые. Так скетч завышает начальную частоту.',
              ' is new, but all four counters are already positive. The sketch overestimates initial frequency.',
            ),
          1,
        )
      const aged = first((e) => e.aged)
      if (aged)
        add(
          aged,
          t(
            'Перед запросом все счётчики этой партиции поделены на два с округлением вниз. Это ослабляет чужие следы.',
            'Before this request, all counters in this partition were halved and rounded down. This reduces interference.',
          ),
          1,
        )
      add(
        total,
        t(
          'Число новых ключей с ненулевым минимумом до обновления — ',
          'New keys with a nonzero minimum before update — ',
        ) +
          events.filter((e) => Math.min(...e.before) > 0).length +
          '.',
        1,
      )
      break
    }
    case 'cmsAge': {
      const id = events[0].shard,
        p = full.model.shards[id].period
      for (const n of [p - 1, p, p * 2]) {
        const replay = get(atTick(n)),
          s = replay.model.shards[id],
          pos = s.positionsForKey(1)
        const read = (j: number) => pos.map((i) => (j === 0 ? replay.before!.read(i) : s.read(i))).join(' ')
        const count = s.entries.find((a) => a.key === 1)!.count
        add(
          atTick(n),
          'P' +
            id +
            ' · t = ' +
            n +
            ' · K01 [' +
            read(0) +
            '] → [' +
            read(1) +
            ']. ' +
            (n < p
              ? t('На следующем шаге модели сработает деление.', 'The next policy update triggers a halving.')
              : t(
                  'Скетч поделён на два с округлением вниз. В слоте K01 по-прежнему count = ',
                  'All sketch counters halve, rounding down. K01 still has slot count ',
                ) +
                count +
                '.'),
          1,
        )
      }
      const last = events.at(-1)!
      add(
        total,
        t(
          'K01 остался в слоте. Это попадание, хотя минимум CMS до обновления равен ',
          'K01 is still resident. This is a hit even though the prior CMS minimum is ',
        ) +
          Math.min(...last.before) +
          '.',
        1,
      )
      break
    }
    case 'decay': {
      const id = events[0].shard,
        p = full.model.shards[id].refresh
      for (const n of [p - 1, p, p * 2, p * 3]) {
        const replay = get(atTick(n)),
          b = replay.before!,
          s = replay.model.shards[id]
        const decay = 'hits[1] ' + fmt(b.hist.hits[1]) + ' × 7/8 → ' + fmt(s.hist.hits[1]) + '. '
        const sat =
          s.repeated || s.policy === 'Smooth'
            ? 'sat ' + fmt(b.saturated) + ' × 7/8 → ' + fmt(b.saturated * 0.875) + '. '
            : ''
        add(
          atTick(n),
          n < p
            ? t(
                'До пересчёта остаётся один шаг модели. Все попадания пока попали в корзину возраста 1.',
                'One policy update until refresh. All hits so far are in age bin 1.',
              )
            : decay +
                sat +
                'q = (7 × ' +
                fmt(b.q) +
                ' + ' +
                b.recent +
                '/' +
                p +
                ') / 8 = ' +
                fmt(s.q) +
                '. ' +
                t(
                  'Новые интервалы теперь пополняют другую корзину.',
                  'New intervals now feed a different bin.',
                ),
          2,
        )
      }
      break
    }
    case 'rankAge': {
      const id = events[0].shard,
        p = full.model.shards[id].refresh
      for (const n of [p + 3, p + 3 + Math.floor((p - 4) / 2), p * 2 - 1]) {
        const s = get(atTick(n)).model.shards[id],
          i = s.entries.findIndex((x) => x.key === 1)
        const a = s.score(i, i < s.window ? s.penalty : 0)
        add(
          atTick(n),
          'K01 · count ' +
            a.count +
            ' · ' +
            t('возраст ', 'age ') +
            a.age +
            ' · score = ' +
            fmt(a.value) +
            ' + ' +
            fmt(a.rank - a.value) +
            ' = ' +
            fmt(a.rank) +
            '. ' +
            t(
              'Возраст увеличивает знаменатель через q + boost. Значение value зависит от корзины возраста.',
              'Age affects the denominator through q + boost. The age bin determines value.',
            ),
        )
      }
      add(
        total,
        t(
          'Попадание по K01 закрывает длинный интервал и сбрасывает возраст до нуля.',
          'The K01 hit closes a long interval and resets its age to zero.',
        ),
        2,
      )
      break
    }
    case 'custom': {
      const i = first((e) => e.hit)
      if (i)
        add(
          i,
          t(
            'Первое попадание. Сравните счётчик записи с минимумом в скетче.',
            'First hit. Compare the resident count with the sketch minimum.',
          ),
          1,
        )
      if (evict)
        add(
          evict,
          t(
            'Первая замена. Таблица показывает ранги всех проверенных кандидатов.',
            'First replacement. The table shows ranks of all sampled candidates.',
          ),
          3,
        )
    }
  }
  if (!['cmsAge', 'decay', 'rankAge'].includes(kind))
    add(
      total,
      compare(1, total) +
        t(
          ' Для сравнения LRU использует всю ёмкость без разбиения.',
          ' The LRU baseline shares the full capacity across all keys.',
        ),
      4,
    )
  return out.sort((a, b) => a.step - b.step)
}
