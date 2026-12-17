import { mix, type History } from './model.ts'
import { binOffset } from './teaching.ts'
import { Replay } from './traces.ts'
import { lower, bin } from './model.ts'
import { t, key, fmt } from './text.ts'
export const tabs = () => [
  t('Партиции', 'Partitions'),
  'Count-Min Sketch',
  t('История', 'History'),
  t('Вытеснение', 'Eviction'),
  t('Журнал', 'Event log'),
]
const fields = (o: Record<string, unknown>) =>
  '<div class="fields">' +
  Object.entries(o)
    .map(([k, v]) => '<div><small>' + k + '</small>' + v + '</div>')
    .join('') +
  '</div>'
const table = (heads: string[], rows: string[]) =>
  '<div class="scroll"><table><thead><tr>' +
  heads.map((h) => '<th>' + h + '</th>').join('') +
  '</tr></thead><tbody>' +
  rows.join('') +
  '</tbody></table></div>'
const row = (cells: unknown[], active = false, attrs = '') =>
  '<tr ' +
  attrs +
  ' class="' +
  (active ? 'focus' : '') +
  '">' +
  cells.map((v) => '<td>' + v + '</td>').join('') +
  '</tr>'
const note = (s: string) => '<p class="explain">' + s + '</p>'
function hitPlot(curve: History, group: number, activeBin?: number) {
  const title = group === 0 ? t('0 · Старт', '0 · New') : t('1 · Повтор', '1 · Reused')
  const peak = Math.max(...curve.hits)
  const bars = Array.from(curve.hits, (hits, i) => {
    if (!hits) return ''
    const x = 480 * binOffset(i)
    const width = 480 * binOffset(i + 1) - x
    const h = (hits / peak) * 72
    return `<rect x="${x}" y="${72 - h}" width="${width * 0.86}" height="${h}"><title>hits[${i}] = ${fmt(hits)}</title></rect>`
  }).join('')
  const marker = activeBin === undefined ? '' :
    `<path d="M${480 * binOffset(activeBin + 0.5)} 0v72" stroke="var(--accent)" stroke-width="2"/>`
  return `<div data-history="${group}" class="hitPlot${activeBin === undefined ? '' : ' receiving'}">
    <b>${title}</b><small>${t('Пик', 'Peak')} · ${fmt(peak)}</small>
    <svg viewBox="0 0 480 72" preserveAspectRatio="none" role="img" aria-label="${title} · hits">${bars}${marker}</svg>
    <small>0</small><small>${t('Корзина', 'Age bin')} → 127</small>
  </div>`
}

export function detail(r: Replay, id: number, tab: number, all: Replay, slot?: number, counter?: number) {
  const { model, last } = r,
    s = model.shards[id],
    e = last?.shard === id ? last : undefined
  const index = slot ?? e?.slot
  const entry = index === undefined ? undefined : s.entries[index]
  const hash = entry ? model.hash(entry.key) : 0n
  const route = entry
    ? fields({
        [t('Ключ', 'Key')]: key(entry.key),
        hash: '0x' + hash.toString(16).padStart(16, '0'),
        mix: '0x' + mix(hash).toString(16).padStart(16, '0'),
        bucket: s.bucket(entry.key),
        [t('Путь поиска до обновления', 'Lookup before update')]:
          e?.key === entry.key ? e.chain.map((j) => '#' + j).join(' → ') || '∅' : '—',
      })
    : ''
  const label = t('Слот', 'Slot'),
    k = t('Ключ', 'Key'),
    age = t('Возраст', 'Age')
  const jump = (n: number, text: string) =>
    '<button class="outlined" data-step="' + n + '">' + text + ' · #' + n + '</button>'
  if (tab === 0) {
    return (
      note(
        t(
          'У каждой партиции свои часы, скетч, история и окно. Выберите партицию или слот, чтобы проверить размещение ключа.',
          'Each partition has its own clock, sketch, history and window. Select a partition or slot to inspect placement.',
        ),
      ) +
      '<div class="partitionGrid">' +
      model.shards
        .map(
          (p, i) =>
            `<button data-part="${i}" class="${i === id ? 'active' : ''}">P${i}<small>${p.entries.length} / ${p.cap}</small><div class="bar"><span style="width:${(100 * p.entries.length) / p.cap}%"></span></div>now ${p.now} · cursor ${p.cursor}</button>`,
        )
        .join('') +
      '</div>' +
      fields({
        n: s.entries.length,
        window: s.window,
        refresh: s.refresh,
        period: s.period,
        recent: s.recent,
        q: fmt(s.q),
        guard: fmt(s.guard),
        boost: fmt(s.boost),
        saturated: fmt(s.saturated),
        protect: String(s.protect),
      }) +
      route +
      '<h3>P' +
      id +
      ' · entries / values</h3>' +
      note(
        t(
          'В Hotter поле link содержит 4 бита count, бит группы и 27 бит next. У других политик next занимает 28 бит. Указатели head и next равны номеру слота плюс один, 0 завершает цепочку. В таблице и на карте номера слотов начинаются с 0.',
          'Hotter packs 4 count bits, a group bit and 27 next bits in link. Other policies use 28 next bits. head and next use slot number plus one, with 0 terminating a chain. Tables and map use zero-based slots.',
        ),
      ) +
      '<div class="subhead">' +
      (entry
        ? '<button data-tab="1" class="outlined">' + key(entry.key) + ' → Count-Min Sketch</button>'
        : '') +
      '</div>' +
      table(
        [
          label,
          t('Область', 'Region'),
          k,
          'value',
          'bucket',
          'count',
          ...(s.repeated ? [t('Группа', 'Group')] : []),
          'last',
          ...(s.high ? ['high'] : []),
          age,
          'link · hex',
          'next',
          'score (d=0)',
        ],
        Array.from({ length: s.cap }, (_, i) => {
          const a = s.entries[i]
          return row(
            [
              i,
              i < s.window ? 'FIFO' + (i === s.cursor ? ' ◂' : '') : 'Main',
              ...(a
                ? [
                    key(a.key),
                    s.values[i],
                    s.bucket(a.key),
                    a.count,
                    ...(s.repeated ? [a.group] : []),
                    a.last,
                    ...(s.high ? [s.high[i]] : []),
                    s.age(i),
                    '0x' + (a.count * 2 ** 28 + a.group * 2 ** 27 + a.next).toString(16).padStart(8, '0'),
                    a.next,
                    fmt(s.score(i).rank),
                  ]
                : ['—']),
            ],
            index === i,
            'data-slot="' + i + '"',
          )
        }),
      ) +
      '<h3 style="margin-top:18px">head[]</h3>' +
      table(
        ['bucket', 'head', t('Цепочка слотов', 'Slot chain')],
        Array.from(s.head, (v, i) =>
          row(
            [
              i,
              v,
              s
                .chain(i)
                .map((j) => '#' + j + ' ' + key(s.entries[j].key))
                .join(' → ') || '—',
            ],
            i === (entry ? s.bucket(entry.key) : e?.bucket),
          ),
        ),
      )
    )
  }
  if (tab === 1) {
    const pos = entry ? s.positionsForKey(entry.key) : []
    const selected = counter ?? pos[0] ?? 0
    const m = pos.length ? Math.min(...pos.map((j) => s.read(j))) : 0
    return (
      '<h3>P' +
      id +
      ' · ' +
      s.size +
      ' × ' +
      s.bits +
      ' ' +
      t('бит', 'bits') +
      ' · ' +
      s.sketch.length +
      ' B</h3>' +
      note(
        s.high
          ? t(
              'WaitRankV2 увеличивает все четыре позиции по очереди и берёт минимальный результат. Повторный индекс может увеличиться дважды.',
              'WaitRankV2 increments all four positions sequentially and takes the minimum result. Duplicate indices may increment twice.',
            )
          : t(
              'Четыре хеша выбирают общие счётчики. Растут только минимальные, до 3. Оценка после обновления равна 2 × min − 1. При вытеснении эти биты остаются до старения.',
              'Four hashes select shared counters. Only the minima increment, up to 3. The estimate after updating is 2 × min − 1. Eviction leaves these bits in place until aging.',
            ),
      ) +
      fields({
        [k]: entry ? key(entry.key) : '—',
        ...Object.fromEntries(pos.map((j, i) => ['h' + (i + 1), '#' + j + ' → ' + s.read(j)])),
        min: entry ? m : '—',
        [t('До деления', 'Until halving')]: s.period - (s.now % s.period),
      }) +
      note(t('Выберите счётчик. Нумерация начинается с нуля.', 'Select a counter. Indices start at zero.')) +
      '<div class="cellgrid">' +
      Array.from({ length: s.size }, (_, j) => {
        const v = s.read(j),
          a = v / (2 ** s.bits - 1)
        return (
          '<button data-counter="' +
          j +
          '" class="' +
          (pos.includes(j) ? 'target' : '') +
          '" title="#' +
          j +
          ' = ' +
          v +
          '" style="background:rgba(66,225,176,' +
          (0.05 + a * 0.88) +
          ');color:' +
          (a > 0.46 ? '#081a1a' : '#b7cadd') +
          ';' +
          (j === selected ? 'box-shadow:inset 0 0 0 2px white' : '') +
          '">' +
          v +
          '</button>'
        )
      }).join('') +
      '</div>' +
      fields({
        '#': selected,
        [t('Значение', 'Value')]: s.read(selected),
        byte: Math.floor((selected * s.bits) / 8),
        bits: s.sketch[Math.floor((selected * s.bits) / 8)].toString(2).padStart(8, '0'),
        [t('Ключи в кэше с этим индексом', 'Resident keys using this counter')]:
          s.entries
            .filter((a) => s.positionsForKey(a.key).includes(selected))
            .map((a) => key(a.key))
            .join(', ') || '—',
      })
    )
  }
  if (tab === 2) {
    const b = e?.hit && !e.skipped ? bin(e.age) : e?.victim ? bin(e.victim.age) : undefined
    return (
      '<h3>P' +
      id +
      ' · ' +
      t('Интервалы повторов', 'Reuse intervals') +
      '</h3>' +
      (s.repeated
        ? note(t(
            'После вставки ключ в группе 0. Первый повтор с интервалом Δ > ' +
              Math.max(1, Math.floor(s.window / 4)) +
              ' ещё учитывается слева. Следующие интервалы до удаления идут вправо. Высота столбцов показывает попадания (hits) в масштабе каждого графика. Рамка отмечает группу завершённого интервала.',
            'Every key starts in group 0. The first hit with a gap Δ > ' +
              Math.max(1, Math.floor(s.window / 4)) +
              ' still counts on the left. All subsequent intervals until removal go on the right. Each chart scales hits to its own peak. The outline marks the group of the completed interval.',
          )) +
          '<div class="hitPlots">' +
          hitPlot(s.hist, 0, e?.group === 0 ? b : undefined) +
          hitPlot(s.repeated, 1, e?.group === 1 ? b : undefined) +
          '</div>'
        : '') +
      note(
        t(
          'Учтённое попадание или вытеснение завершает интервал (ends). Только попадания пополняют hits. partial учитывает время в последней корзине. При пересчёте fit объединяет соседние интервалы для оценки hits / time, затем статистика затухает с коэффициентом 0,875.',
          'A recorded hit or eviction completes an interval (ends). Only hits increase hits. partial tracks exposure in its last bin. At a refresh, fit pools adjacent intervals to estimate hits / time. Statistics decay by a factor of 0.875.',
        ),
      ) +
      fields({
        now: s.now,
        [t('До пересчёта', 'Until refresh')]: s.refresh - (s.now % s.refresh),
        recent: s.recent,
        q: fmt(s.q),
        S: fmt(s.concentration),
        X: fmt(s.saturation),
        saturated: fmt(s.saturated),
        guard: fmt(s.guard),
        boost: fmt(s.boost),
        protect: String(s.protect),
      }) +
      note(
        t(
          'В Hotter и Smooth концентрация длинных интервалов S усиливает защиту, а доля насыщенных попаданий X ослабляет её. guard уменьшает value и повышает штраф окна. boost ускоряет падение частотной части ранга. Если Hotter распознаёт повторное чтение пакета по двум гистограммам, он обнуляет guard и boost до следующего пересчёта.',
          'In Hotter and Smooth, concentrated long intervals (S) raise protection. Hits on saturated counts (X) weaken it. guard reduces value and increases the window penalty. boost accelerates decay of the frequency term. When the two histories indicate repeated batches, Hotter sets guard and boost to zero until the next update.',
        ),
      ) +
      '<div class="historyTables">' +
      (s.repeated ? [s.hist, s.repeated] : [s.hist])
        .map(
          (curve, group) =>
            '<div>' +
            (s.repeated ? '<h4>' + (group === 0 ? t('0 · Старт', '0 · New') : t('1 · Повтор', '1 · Reused')) + '</h4>' : '') +
            table(
              ['bin', age, 'ends', 'hits', 'partial', 'value'],
              Array.from({ length: 128 }, (_, i) =>
                row(
                  [
                    i,
                    lower(i) + '–' + (lower(i + 1) - 1),
                    fmt(curve.ends[i]),
                    fmt(curve.hits[i]),
                    fmt(curve.partial[i]),
                    fmt(curve.value[i]),
                  ],
                  i === b && group === e?.group,
                ),
              ),
            ) + '</div>',
        )
        .join('') +
      '</div>'
    )
  }
  if (tab === 3) {
    const prev = r.events.findLastIndex((a) => a.shard === id && !!a.victim) + 1
    const next = all.events.findIndex((a, i) => i >= r.step && a.shard === id && !!a.victim) + 1
    const v = e?.victim
    const residue = v ? s.positionsForKey(v.key) : []
    return (
      '<h3>P' +
      id +
      ' · ' +
      t('Выбор жертвы', 'Victim selection') +
      '</h3>' +
      note(
        t(
          'При заполненной партиции кандидат из окна получает штраф d. Уходит первый с минимальным рангом. Выборка может повторять слоты. Новый ключ входит в окно.',
          'When full, the window candidate incurs a penalty d. The first minimum rank loses. Sampling may repeat slots. The new key enters the window.',
        ),
      ) +
      '<div class="subhead">' +
      (prev && prev !== r.step ? jump(prev, t('Последнее вытеснение', 'Last eviction')) : '') +
      (next ? jump(next, t('Следующее вытеснение', 'Next eviction')) : '') +
      '</div>' +
      note('a = ' + age + ' + 1 · score = value[bin(a)] + (count − d) / (period + (q + boost) × a)') +
      (!v
        ? note(t('На этом шаге в партиции нет вытеснения.', 'No eviction here on this step.'))
        : fields({
            [t('Вытеснен', 'Evicted')]: key(v.key),
            [t('Перенос в Main', 'Promoted to Main')]: e.promoted !== undefined ? key(e.promoted) : '—',
            period: s.period,
            q: fmt(s.q),
            boost: fmt(s.boost),
          }) +
          note(
            key(v.key) +
              t(
                ' больше нет в партиции. Его позиции в скетче после замены показаны ниже. Счётчики могут быть общими с другими ключами.',
                ' is no longer in this partition. Its sketch positions after replacement are shown below. Other keys can share those counters.',
              ),
          ) +
          fields({
            ...Object.fromEntries(residue.map((j, i) => ['h' + (i + 1), '#' + j + ' → ' + s.read(j)])),
            min: Math.min(...residue.map((j) => s.read(j))),
          }) +
          table(
            ['#', label, k, 'count', age, 'd', 'value', 'score'],
            e.candidates.map((a, i) =>
              row(
                [i, a.slot, key(a.key), a.count, a.age, fmt(a.penalty), fmt(a.value), fmt(a.rank)],
                a === v,
              ),
            ),
          ))
    )
  }
  return (
    note(
      t(
        'Последние 100 запросов по всем партициям. Нажмите на строку для перехода. Возврат определяется по журналу, который не участвует в политике кэша.',
        'Last 100 requests across partitions. Click a row to rewind. The replay log tracks returns independently of cache policy.',
      ),
    ) +
    table(
      [
        '#',
        k,
        'P',
        label,
        'Hotter',
        'LRU',
        'min → f',
        t('Вытеснен', 'Evicted'),
        t('Возврат после шага', 'Evicted at'),
        t('Обновление', 'Update'),
      ],
      r.events
        .slice(-100)
        .reverse()
        .map((a, i) =>
          row(
            [
              r.step - i,
              key(a.key),
              a.shard,
              a.slot,
              a.hit ? 'HIT' : 'MISS',
              a.lruHit ? 'HIT' : 'MISS',
              a.skipped ? '—' : Math.min(...a.before) + ' → ' + a.frequency,
              a.victim ? key(a.victim.key) : '—',
              a.returned || '—',
              (a.aged ? '÷2 ' : '') + (a.fit ? 'fit' : ''),
            ],
            i === 0,
            'data-step="' + (r.step - i) + '"',
          ),
        ),
    )
  )
}
