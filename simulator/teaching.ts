import { bin, mix, lower, type Shard, type Event } from './model.ts'
import type { Replay } from './traces.ts'
import { key, t, fmt } from './text.ts'

// Give the first 32 bins 80% of the width in the flow and in History.
export const binOffset = (i: number) => i < 32 ? i / 40 : 0.8 + (i - 32) / 480

export function counts(s: Shard) {
  const values = new Uint32Array(16)
  for (const e of s.entries) values[e.count]++
  return values
}

// A read-only timeline annotation. Policy decisions never consult later events.
export function windowStay(events: Event[], id: number, slot: number, current: number) {
  const fills = (e: Event) => !e.hit && e.shard === id && e.slot === slot
  let start = current - 1
  while (start >= 0 && !fills(events[start])) start--
  if (start < 0) return
  let end = current,
    hits = 0,
    other = 0,
    localInserts = 0
  while (end < events.length && !fills(events[end])) {
    const e = events[end++]
    if (e.shard !== id) other++
    else if (e.hit) hits++
    else localInserts++
  }
  return { since: start + 1, until: end < events.length ? end + 1 : undefined, hits, other, localInserts }
}
export function fifoSummary(events: Event[], id: number, slot: number, current: number) {
  const stay = windowStay(events, id, slot, current)
  if (!stay) return ''
  const { since, until, hits, other, localInserts } = stay
  const next = until ? events[until - 1] : undefined
  return (
    t('В окне с шага ', 'In FIFO since step ') +
    since +
    '. ' +
    (next
      ? t('На шаге ', 'At step ') +
        until +
        (next.promoted !== undefined
          ? t(' ключ перейдёт в Main.', ' the key moves to Main.')
          : t(' ключ будет вытеснен.', ' the key is evicted.'))
      : t('До конца трассы останется здесь.', 'Stays here until the end.')) +
    t(' До этого момента попаданий в P', ' Until then, hits in P') +
    id +
    ' — ' +
    hits +
    t(', запросов к другим партициям — ', ', requests to other partitions — ') +
    other +
    (localInserts
      ? t(', вставок в другие слоты — ', ', insertions into other slots — ') + localInserts
      : '') +
    '.'
  )
}

export function explain(x: number, detail: string, s: Shard) {
  const info = (title: string, ru: string, en: string) => [title, t(ru, en), detail]
  if (x < 110)
    return info(
      t('Запрос', 'Request'),
      'Хеш ключа выбирает одну партицию. HIT означает, что ключ найден. При MISS после поиска выполняется вставка. В обоих случаях часы идут вперёд один раз.',
      'The key hash selects one partition. HIT means the key is present. A MISS triggers an insertion. Both paths advance the local clock exactly once.',
    )
  if (x < 196)
    return info(
      t('Партиция и локальные часы', 'Partition and local clock'),
      'У каждой партиции свои слоты, скетч и история. Дробь показывает занятость. t растёт только на запросах этой партиции. Рядом с fit и ÷2 указано, сколько запросов осталось до пересчёта и старения. recent считает попадания после пересчёта.',
      'Each partition owns its slots, sketch and history. The fraction shows occupancy. Only local requests advance t. The fit and ÷2 labels count down to refresh and halving. recent counts hits since the last refresh.',
    )
  if (x < 307)
    return info(
      t('head[] · начало цепочки', 'head[] · chain heads'),
      'Хеш выбирает корзину слева. Число справа указывает на первый слот плюс один. Например, 3 означает слот #2, прочерк означает 0 и пустую цепочку. При коллизии проверяем ключ и идём по next.',
      'The hash selects the bucket on the left. Its right value is the first slot plus one. For example, 3 means slot #2. A dash means zero, an empty chain. On a collision, compare keys and follow next.',
    )
  if (x < 412)
    return info(
      t('Окно FIFO · курсор ▸', 'FIFO window · cursor ▸'),
      'Курсор сдвигается только при вставке в полную партицию. Попадания и заполнение свободных слотов его не двигают. Ключ под курсором либо переходит в Main, либо вытесняется. Авто = max(1, ⌊' +
        s.cap +
        ' / 100⌋) = ' +
        Math.max(1, Math.floor(s.cap / 100)) +
        '. Сейчас слотов в окне — ' +
        s.window +
        '.',
      'Only insertion into a full partition advances the cursor. Hits and filling free slots leave it in place. The cursor entry moves to Main or leaves the cache. Auto = max(1, ⌊' +
        s.cap +
        ' / 100⌋) = ' +
        Math.max(1, Math.floor(s.cap / 100)) +
        '. Current size is ' +
        s.window +
        '.',
    )
  if (x < 714)
    return info(
      t('Основная область · слоты', 'Main region · slots'),
      'Слева ключ, справа его 4-битный count до 15. При попадании count растёт, last получает время запроса. next связывает ключи одной корзины. Чем ниже score, тем вероятнее вытеснение при сравнении.',
      'Left is the key, right its 4-bit count up to 15. Hits raise count and set last to the request time. next links entries in one bucket. A low score makes an entry more vulnerable when sampled.',
    )
  if (x < 994) {
    if (detail.includes('вытеснен') || detail.includes('evicted'))
      return info(
        t('След вытесненного ключа', 'Evicted key trace'),
        'Имя берём из журнала симулятора. В скетче остались четыре общих счётчика. Их могут изменить коллизии и старение. Даже при ненулевом минимуме возврат будет промахом.',
        'The name comes from the replay log. Four shared counters remain in the sketch. Collisions and aging may change them. Even a positive minimum cannot turn a return into a hit.',
      )
    return info(
      x < 913 ? 'Count-Min Sketch' : t('Адрес → значение', 'Address → value'),
      'Один скетч на партицию. Четыре адреса ключа могут совпасть с чужими. ' +
        (s.high
          ? 'Увеличиваем все четыре по очереди и берём минимум результатов.'
          : 'Увеличиваем только минимальные счётчики до 3. Оценка f = 2 × новый минимум − 1.') +
        ' Каждые ' +
        s.period +
        ' местных запросов делим все значения на два, округляя вниз.',
      'One sketch per partition. The four addresses may overlap with other keys. ' +
        (s.high
          ? 'Increment all four sequentially and take the minimum result.'
          : 'Only the minima increase, up to 3. The estimate f = 2 × new minimum − 1.') +
        ' Every ' +
        s.period +
        ' local requests, all counters halve, rounding down.',
    )
  }
  if (x < 1208) {
    const notes = {
      ends: t(
        'Сюда попадают интервалы, которые закончились попаданием или вытеснением.',
        'Intervals ending in either a hit or an eviction contribute here.',
      ),
      hits: t(
        'Засчитываются только интервалы, завершённые попаданием.',
        'Only intervals ending in a hit contribute here.',
      ),
      partial: t(
        'Учитывает часть времени от нижней границы последней корзины до конца интервала включительно.',
        'Counts exposure from the lower bound of the last bin through the end of the interval.',
      ),
      value: t(
        'Оценка будущих попаданий на единицу времени. При пересчёте fit объединяет соседние корзины и пересчитывает эту оценку.',
        'Expected hits per unit of time. At refresh, fit pools adjacent bins and recomputes the estimate.',
      ),
    }
    const name = (Object.keys(notes) as (keyof typeof notes)[]).find((n) => detail.includes(n))
    return info(
      t('Гистограмма интервалов', 'Interval histogram') + (name ? ' · ' + name : ''),
      (s.repeated
        ? 'Слева — интервалы после вставки, справа — после первого повтора с паузой больше ' + Math.max(1, Math.floor(s.window / 4)) + '. У каждой строки свой масштаб. '
        : 'Общая для всех ключей партиции. ') +
        'По горизонтали — возраст в запросах партиции. ' +
        (name ? notes[name] : '128 корзин. Первые 32 показаны крупнее.') +
        ' Каждые ' +
        s.refresh +
        ' запросов вес ends, hits и partial умножается на 7/8.',
      (s.repeated
        ? 'Left shows intervals after insertion. Right shows intervals following a hit with a gap above ' + Math.max(1, Math.floor(s.window / 4)) + '. Each row is scaled separately. '
        : 'Shared across keys in this partition. ') +
        'Age on the horizontal axis is measured in local requests. ' +
        (name ? notes[name] : '128 bins. The first 32 are enlarged.') +
        ' Every ' +
        s.refresh +
        ' requests, ends, hits and partial are weighted by 7/8.',
    )
  }
  if (x < 1348) {
    const note = detail.startsWith('guard')
      ? t(
          'Уменьшает вклад value и увеличивает штраф кандидата из окна.',
          'Reduces the contribution of value and raises the window penalty.',
        )
      : detail.startsWith('sat')
        ? t(
            'В Hotter и Smooth это взвешенное число попаданий при count = 15. На границе эпохи старое значение умножается на 7/8.',
            'In Hotter and Smooth this counts weighted hits at count = 15. Prior mass is multiplied by 7/8 each epoch.',
          )
        : detail.startsWith('boost')
          ? t(
              'Чем больше boost, тем быстрее убывает частотная часть ранга с возрастом.',
              'Higher boost makes the frequency term shrink faster with age.',
            )
          : detail.startsWith('q ')
            ? t(
                'Сглаженная доля попаданий. Новый q = (7 × q + recent / refresh) / 8.',
                'Smoothed hit rate. New q = (7 × q + recent / refresh) / 8.',
              )
            : detail.startsWith('protect')
              ? t(
                  'Adaptive повышает штраф кандидата окна при защите резидентов.',
                  'Adaptive increases the window penalty when resident protection is active.',
                )
              : t(
                  'Низкий ранг означает меньший приоритет при выборе жертвы.',
                  'Lower rank makes an entry an earlier eviction candidate.',
                )
    return [
      t('Модель ранга', 'Rank model'),
      note + '  score = value + (count − d) / (period + (q + boost) × (age + 1)).',
      detail,
    ]
  }
  return info(
    t('Распределение count · расчёт симулятора', 'Count distribution · simulator calculation'),
    'По горизонтали — счётчик от 1 до 15. Высота — число занятых слотов с таким count, включая FIFO. Столбец подсвечивает ключи той же группы. Hotter хранит отдельные count и не использует эту диаграмму в решениях.',
    'The horizontal axis is count from 1 to 15. Height shows the number of occupied slots at that count, including FIFO. Each bar highlights matching keys. Hotter stores the individual counts and does not use this chart for decisions.',
  )
}

export const stops = [0.08, 0.25, 0.37, 0.5, 0.65, 0.84, 0.955]
export function stage(v: number) {
  return [0.19, 0.32, 0.44, 0.56, 0.77, 0.91, 1.01].findIndex((end) => v < end)
}
export function explainStage(r: Replay, v: number) {
  const a = r.last!,
    s = r.model.shards[a.shard],
    prev = r.before!,
    k = key(a.key),
    victim = a.victim
  const row = (name: string, value: string | number) => [name, String(value)]
  const n = stage(v)
  const card = (title: string, desc: string, ...rows: string[][]) => ({ title, desc, rows, n, k })
  if (a.skipped && n >= 2) {
    return card(
      t('Попадание без обновления модели', 'Hit without a policy update'),
      t(
        'Каждый ключ имеет свой счётчик. После первых двух чтений модель учитывает чтения 18, 34, 50 и далее с шагом 16. Значение возвращается при каждом попадании.',
        'Each key has its own counter. After the first two hits, the model records reads 18, 34, 50 and so on. Every hit returns the value.',
      ),
      row(t('Чтение ключа', 'Read number'), a.readNumber!),
      row('t', s.now),
      row('last', s.entries[a.slot].last),
      row('count', s.entries[a.slot].count),
    )
  }
  switch (n) {
    case 0: {
      const h = r.model.hash(a.key)
      return card(
        t('Выбираем партицию', 'Route the key'),
        t('Первый хеш выбирает P', 'The first hash selects P') +
          a.shard +
          t('. Перемешиваем биты для локального поиска.', '. Mix the bits again for local lookup.'),
        row('hash', '0x' + h.toString(16).padStart(16, '0')),
        row('mix', '0x' + mix(h).toString(16).padStart(16, '0')),
      )
    }
    case 1: {
      const chain = a.chain.map((i) => '#' + i + ' ' + key(prev.entries[i].key))
      return card(
        t('Ищем в цепочке', 'Follow the chain'),
        a.hit
          ? t('Ключ найден. Вернём значение из этого слота.', 'Key found. Return the value from this slot.')
          : t(
              'Ключа нет. Промах учтём один раз при вставке.',
              'Key absent. Count this miss once, at insertion.',
            ),
        row(
          'head[' + a.bucket + ']',
          prev.head[a.bucket] + ' → ' + (prev.head[a.bucket] ? '#' + (prev.head[a.bucket] - 1) : '∅'),
        ),
        row(
          a.hit ? 'HIT' : 'MISS',
          chain.length > 4 ? [...chain.slice(0, 2), '…', chain.at(-1)].join(' → ') : chain.join(' → ') || '∅',
        ),
      )
    }
    case 2: {
      const title = a.fit
        ? t('Пересчитываем ранги', 'Refresh ranks')
        : a.aged
          ? t('Старим скетч', 'Age the sketch')
          : t('Двигаем часы', 'Advance the clock')
      const aging = a.aged ? t(' Делим CMS на 2 до записи запроса.', ' Halve CMS before the update.') : ''
      return card(
        title,
        a.fit
          ? t(
              'fit обновляет value. Вес истории умножаем на 7/8.',
              'fit updates value. Multiply history weights by 7/8.',
            ) + aging
          : t('Часы остальных партиций стоят.', 'Other partition clocks stay put.') + aging,
        row('P' + a.shard + ' · t', prev.now + ' → ' + s.now),
        a.fit
          ? row('q', fmt(prev.q) + ' → ' + fmt(s.q))
          : row(t('До fit', 'Until fit'), s.refresh - (s.now % s.refresh)),
        a.aged
          ? row('CMS · ÷2', a.positions.map((j) => prev.read(j)).join(' ') + ' → ' + a.before.join(' '))
          : row(t('До ÷2', 'Until ÷2'), s.period - (s.now % s.period)),
      )
    }
    case 3:
      return card(
        t('Обновляем частоты', 'Update frequencies'),
        s.high
          ? t(
              'Увеличиваем четыре счётчика по очереди. Берём минимум полученных значений.',
              'Increment all four in sequence and take the minimum result.',
            )
          : Math.min(...a.before) === 3
            ? t(
                'Все четыре счётчика уже на пределе. Минимум остаётся равным 3.',
                'All four counters are saturated. The minimum stays at 3.',
              )
            : t(
                'Увеличиваем только минимальные счётчики. Совпавший адрес растёт один раз.',
                'Increment only the smallest counters. Each repeated address increases once.',
              ),
        row(t('Адреса', 'Indices'), a.positions.join(' · ')),
        row('CMS', a.before.join(' ') + ' → ' + a.after.join(' ')),
        row('f', s.high ? String(a.frequency) : '2 × ' + Math.min(...a.after) + ' − 1 = ' + a.frequency),
      )
    case 4: {
      if (a.hit)
        return card(
          t('Обновляем слот', 'Update the slot'),
          s.repeated ? t(
            'Берём максимум из f и count с прибавкой 1 только после паузы больше ⌊C/16⌋. Предел равен 15.',
            'Take the larger of f and the resident count. Only add 1 to the resident count after a gap above floor(C/16). Cap at 15.',
          ) : t(
            'Берём большее из f и count + 1. Предел равен 15.',
            'Take the larger of f and count + 1, capped at 15.',
          ),
          row('count', a.prevCount + ' → ' + s.entries[a.slot].count),
          row('last', prev.entries[a.slot].last + ' → ' + s.now),
        )
      if (!victim)
        return card(
          t('Занимаем свободный слот', 'Fill a free slot'),
          t(
            'Пока есть свободные слоты, заполняем массив по порядку.',
            'Fill the array in order while space remains.',
          ),
          row('slot', '#' + a.slot),
          row('count', a.frequency),
        )
      const candidate = a.candidates[0]
      return card(
        t('Выбираем жертву', 'Choose a victim'),
        a.promoted !== undefined
          ? key(a.promoted) +
              t(
                ' переходит из FIFO в основную область. Минимальный ранг у ',
                ' moves from FIFO to Main. Lowest rank belongs to ',
              ) +
              key(victim.key) +
              '.'
          : t(
              'Кандидат из FIFO уходит. Слоты основной области остаются на месте.',
              'The FIFO candidate leaves. Main slots stay in place.',
            ),
        row('FIFO', key(candidate.key) + ' · ' + fmt(candidate.rank)),
        row(t('Уходит', 'Evict'), key(victim.key) + ' · ' + fmt(victim.rank)),
        row(t('Проверок', 'Checks'), a.candidates.length),
      )
    }
    case 5: {
      const age = a.hit ? a.age : victim?.age
      if (!age)
        return card(
          t('Начинаем интервал', 'Start the interval'),
          t(
            'Первое размещение открывает интервал. Статистика появится при попадании или вытеснении.',
            'A new interval starts here. A hit or eviction will close it.',
          ),
          row('last', s.now),
          row('age', 0),
        )
      const b = bin(age)
      return card(
        t('Записываем интервал', 'Record an interval') + (s.repeated ? t(' · группа ', ' · group ') + a.group : ''),
        a.hit
          ? t('Повтор ключа пополняет и ends, и hits.', 'A reuse increments both ends and hits.')
          : key(victim!.key) +
              t(
                ' вытеснен. Интервал завершён без попадания.',
                ' is evicted. The interval ends without a hit.',
              ),
        row('age → bin', age + ' → ' + b),
        row('ends / hits', a.hit ? '+1 / +1' : '+1 / +0'),
        row('partial', '+' + (age - lower(b) + 1)),
      )
    }
    default:
      return card(
        t('Результат', 'Result'),
        a.returned
          ? t('Ключ был вытеснен на шаге ', 'Key evicted at step ') +
              a.returned +
              t('. Возврат остаётся промахом.', '. Its return is a miss.')
          : a.hit
            ? t(
                'Сохранили ключ на месте. Отсчёт возраста начался заново.',
                'The key stayed in place. Its age restarts at zero.',
              )
            : t('Новый ключ добавлен в начало цепочки корзины.', 'The new key now heads the bucket chain.'),
        row(a.hit ? 'HIT' : 'MISS', 'P' + a.shard + ' · #' + a.slot + ' · count ' + s.entries[a.slot].count),
        row('head[' + a.bucket + ']', prev.head[a.bucket] + ' → ' + s.head[a.bucket]),
      )
  }
}
