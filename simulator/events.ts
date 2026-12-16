import { bin, lower } from './model.ts'
import type { Replay } from './traces.ts'
import { fmt, key, t } from './text.ts'

export type Note = { id: string; label: string; at: number; priority: number; data: string; why: string }
const change = (a: number, b: number) => fmt(a) + ' → ' + fmt(b)
export function requestEvents(r: Replay) {
  const e = r.last,
    p = r.before,
    notes: Note[] = []
  if (!e || !p) return notes
  const s = r.model.shards[e.shard],
    k = key(e.key),
    v = e.victim,
    oldMin = Math.min(...e.before)
  const add = (id: string, label: string, at: number, priority: number, data: string, why: string) =>
    notes.push({ id, label, at, priority, data, why })
  if (e.chain.length > Number(e.hit)) {
    add(
      'chain',
      t('Общая корзина', 'Shared bucket'),
      0.25,
      1,
      'head[' + e.bucket + '] → ' + e.chain.map((i) => '#' + i).join(' → '),
      t(
        'В корзине есть чужой ключ. Проверяем ключи по next, чтобы не вернуть чужое значение.',
        'Another key shares the bucket. Follow next and compare keys to avoid returning the wrong value.',
      ),
    )
  }
  if (e.readNumber !== undefined) {
    add(
      'sample',
      t('Счётчик чтений', 'Read counter'),
      0.37,
      8,
      k + ' · #' + e.readNumber + ' · t = ' + s.now,
      e.skipped
        ? t(
            'Значение найдено. Растёт только счётчик чтений ключа. Время модели, CMS и обе гистограммы остаются прежними.',
            'Hit. Only the key’s read counter advances. The model clock, CMS and both histories stay unchanged.',
          )
        : t(
            'В режиме совместного чтения модель учитывает первые два попадания по каждому ключу, затем каждое шестнадцатое.',
            'In shared read mode, the model records the first two hits per key and then every sixteenth hit.',
          ),
    )
    if (e.skipped) return notes
  }
  if (e.fit) {
    // fit reads the old samples, then decays their weights before the current interval closes.
    const previous = p.history(e.group)
    const b = Array.from(previous.hits).reduce((best, x, i) => (x > previous.hits[best] ? i : best), 1)
    const n = previous.hits[b]
    add(
      'decay',
      t('История × ⅞', 'History × ⅞'),
      0.38,
      10,
      'hits[' + b + '] ' + change(n, n * 0.875),
      t('Каждые ', 'Every ') +
        s.refresh +
        t(
          ' событий модели уменьшаем вес ends, hits и partial. Новая нагрузка постепенно перевесит старую. Текущий интервал учтём позже.',
          ' local policy events we downweight ends, hits and partial. New patterns can gradually outweigh old ones. The current interval is added later.',
        ),
    )
    add(
      'fit',
      t('Пересчёт value', 'Refit value'),
      0.38,
      6,
      'value[' + b + '] ' + change(previous.value[b], s.history(e.group).value[b]),
      t(
        'По истории до затухания оцениваем попадания за единицу времени. Объединяем соседние корзины, чтобы редкий всплеск не завысил выгоду ожидания.',
        'Estimate hits per unit of time from history before decay. Pool adjacent bins to reduce the influence of isolated spikes.',
      ),
    )
    add(
      'q',
      t('Сглаживание q', 'Smooth q'),
      0.38,
      4,
      'q ' + change(p.q, s.q) + ' · recent ' + p.recent + ' → 0',
      t('Даём доле попаданий за период ', 'Give the recent hit ratio ') +
        p.recent +
        '/' +
        s.refresh +
        t(
          ' вес ⅛. Так один неудачный отрезок слабее влияет на штраф за возраст.',
          ' a weight of ⅛ so a short slump has less impact on the age penalty.',
        ),
    )
    if (s.repeated || s.policy === 'Smooth') {
      add(
        'sat',
        'sat × ⅞',
        0.38,
        3,
        'sat ' + change(p.saturated, p.saturated * 0.875),
        t(
          'Уменьшаем вес старых попаданий при count = 15. Иначе прежние лидеры слишком долго влияли бы на защиту Main.',
          'Downweight past hits at count 15 so former leaders have less influence on protection in Main.',
        ),
      )
      add(
        'guard',
        'guard · boost',
        0.38,
        5,
        'guard ' + change(p.guard, s.guard) + ' · boost ' + change(p.boost, s.boost),
        t(
          'Политика подстраивается под повторы. guard снижает вклад value и усиливает штраф FIFO. boost ускоряет снижение ранга с возрастом.',
          'The policy adapts to reuse. Guard reduces value and raises the FIFO penalty. Boost makes rank fall faster with age.',
        ),
      )
    }
    if (s.policy === 'Adaptive')
      add(
        'protect',
        'protect',
        0.38,
        5,
        'protect ' + change(+p.protect, +s.protect),
        s.protect
          ? t(
              'Защита активна. Обнуляем value и отклоняем кандидатов FIFO с count ≤ 2, чтобы сдержать перебор.',
              'Protection is on. Clear value and reject FIFO candidates with count ≤ 2 to limit scan pollution.',
            )
          : t(
              'Защита выключена. Модель учитывает value, а у FIFO больше шансов пройти в Main.',
              'Protection is off. The model uses value and FIFO candidates have a better chance of entering Main.',
            ),
      )
  }
  if (e.aged) {
    let changed = 0
    for (let i = 0; i < p.size; i++) if (p.read(i)) changed++
    const watched = r.trace.watch ?? e.key,
      pos = p.positionsForKey(watched),
      before = pos.map((j) => p.read(j))
    add(
      'halve',
      'CMS ÷ 2',
      0.4,
      11,
      key(watched) + ' [' + before.join(' ') + '] → [' + before.map((n) => n >> 1).join(' ') + ']',
      t('Каждые ', 'Every ') +
        s.period +
        t(
          ' местных запросов делим весь скетч с округлением вниз, чтобы забыть старые частоты. Затронуто ',
          ' local requests the entire sketch halves, rounding down to forget old frequencies. Changed ',
        ) +
        changed +
        '/' +
        s.size +
        t(' ячеек. count в слотах сохраняется.', ' cells. Slot counts stay intact.'),
    )
  }
  if (r.trace.watch !== undefined && r.trace.watch !== e.key) {
    const i = p.entries.findIndex((a) => a.key === r.trace.watch)
    if (i >= 0 && s.entries[i]?.key === r.trace.watch) {
      const before = p.score(i),
        after = s.score(i)
      add(
        'age',
        t('Возраст', 'Age'),
        0.95,
        5,
        key(before.key) +
          ' · age ' +
          change(before.age, after.age) +
          ' · score ' +
          change(before.rank, after.rank),
        t(
          'Ключ ждал ещё один местный запрос. count остался ',
          'The key waited one more local request. Count stayed at ',
        ) +
          before.count +
          t(
            '. При q + boost > 0 частотная часть ранга уменьшается с возрастом. Итог зависит и от value.',
            '. When q + boost > 0, age reduces the frequency term. The total rank also depends on value.',
          ),
      )
    }
  }
  if (e.returned)
    add(
      'return',
      t('Возврат', 'Return'),
      0.45,
      9,
      k + ' · MISS · min ' + oldMin + ' · f = ' + e.frequency,
      t('Ключ вытеснен на шаге ', 'Evicted at step ') +
        e.returned +
        (oldMin
          ? t(
              '. Значения в CMS дают стартовую частоту, хотя за данными пришлось идти снова.',
              '. Surviving CMS counters provide a starting frequency even though the data must be fetched again.',
            )
          : t(
              '. Минимум обнулился, поэтому прежняя популярность не даёт преимущества.',
              '. The minimum fell to zero, so past popularity gives no advantage.',
            )),
    )
  if (e.firstSeen && oldMin > 0)
    add(
      'false',
      t('Чужая частота', 'False frequency'),
      0.45,
      9,
      k + ' · min ' + oldMin + ' · f = ' + e.frequency,
      t(
        'Это первый запрос ключа. Все четыре адреса уже заняты чужими счётчиками, поэтому новичок получает завышенный count.',
        'This key is new. Other keys have already raised all four counters, giving the newcomer an inflated count.',
      ),
    )
  const capped = oldMin === (1 << s.bits) - 1
  add(
    'cms',
    capped ? t('Предел CMS', 'CMS full') : t('Запись в CMS', 'CMS update'),
    0.51,
    2,
    e.before.join(' ') + ' → ' + e.after.join(' ') + ' · f = ' + e.frequency,
    capped
      ? t(
          'Все четыре счётчика достигли предела. До деления CMS больше не различает частоту этих повторов. Счётчик слота может продолжать расти.',
          'All four counters are full. Until halving, the sketch loses track of further repeats. The slot count can still grow.',
        )
      : s.high
        ? t(
            'Чтобы сохранить след запроса, увеличиваем четыре счётчика по очереди до 15. Оценку даёт минимум результатов.',
            'To retain a trace of this request, increment each counter in sequence up to 15. Use the minimum result.',
          )
        : t(
            'Увеличиваем только минимальные ячейки, чтобы меньше завышать частоты соседей. По новому минимуму m получаем f = 2m − 1.',
            'Increment only the smallest cells to limit inflation for other keys. The new minimum m gives f = 2m − 1.',
          ),
  )
  if (v) {
    const c = e.candidates[0]
    add(
      'contest',
      t('Выбор жертвы', 'Victim selection'),
      0.65,
      7,
      'FIFO ' +
        key(c.key) +
        ' ' +
        fmt(c.rank) +
        ' · ' +
        t('уходит ', 'evict ') +
        key(v.key) +
        ' ' +
        fmt(v.rank),
      e.candidates.length === 1
        ? t(
            'Кандидат окна уходит без выборки Main. Это экономит сравнения при заведомом отказе или отсутствии Main.',
            'The window entry leaves without sampling Main. This saves comparisons on early rejection or when Main is empty.',
          )
        : t('Сравниваем кандидата FIFO со штрафом d = ', 'Compare the FIFO candidate at penalty d = ') +
            fmt(c.penalty) +
            t(
              ' и выборку Main. Минимальный ранг проигрывает, при равенстве остаётся первый выбранный кандидат на вытеснение.',
              ' with a Main sample. Lowest rank loses, with the first candidate losing ties.',
            ),
    )
    if (e.promoted !== undefined)
      add(
        'promote',
        t('Переход в Main', 'Promotion'),
        0.71,
        8,
        key(e.promoted) + ' #' + e.slot + ' → #' + v.slot,
        t(
          'Кандидат окна выиграл сравнение. Переносим его вместе с count и last, чтобы сохранить историю повторов и освободить вход для новичка.',
          'The window candidate wins. Move its count and last along with it to retain its history and free the entry slot.',
        ),
      )
    add(
      'evict',
      t('Вытеснение', 'Eviction'),
      0.8,
      5,
      key(v.key) +
        ' · #' +
        v.slot +
        ' · CMS [' +
        s
          .positionsForKey(v.key)
          .map((j) => s.read(j))
          .join(' ') +
        ']',
      t(
        'Освобождаем слот и удаляем ссылку из цепочки. Счётчики CMS общие, поэтому их очистка затронула бы другие ключи.',
        'Free the slot and unlink its entry. Clearing shared CMS counters would erase evidence for other keys too.',
      ),
    )
    add(
      'fifo',
      'FIFO',
      0.8,
      3,
      k + ' → #' + e.slot + ' · ▸ ' + change(p.cursor, s.cursor),
      s.window === 1
        ? t(
            'Вставка в полную партицию заменяет ключ в единственном слоте окна. Курсор обходит круг и снова указывает на #0.',
            'Insertion into a full partition replaces the only window entry. The cursor wraps right back to #0.',
          )
        : t(
            'Новая запись заняла место старейшей в окне. Курсор теперь указывает на следующего кандидата. Попадания его не сдвигают.',
            'The new key takes the oldest window position. The cursor points to the next candidate. Hits leave it in place.',
          ),
    )
  } else if (!e.hit)
    add(
      'fill',
      t('Свободный слот', 'Free slot'),
      0.8,
      3,
      k + ' → #' + e.slot + ' · count ' + e.frequency,
      t(
        'В партиции есть место. Сохраняем запись с оценкой CMS, чтобы учесть возможные прошлые обращения. Курсор FIFO остаётся на месте.',
        'There is room. Start with the CMS estimate to reflect possible past requests. The FIFO cursor stays put.',
      ),
    )
  else {
    const n = s.entries[e.slot].count
    add(
      'count',
      n === 15 ? t('Предел count', 'Count limit') : 'count',
      0.8,
      4,
      k + ' · count ' + change(e.prevCount, n) + ' · last ' + change(p.entries[e.slot].last, s.now),
      s.repeated
        ? t('К частоте слота прибавляем единицу только после паузы больше ⌊C/16⌋. Оценка CMS учитывает события модели. Предел равен 15.', 'Increase the resident count only after a gap above floor(C/16). The sketch counts policy events. Cap the result at 15.')
        : n === 15
        ? t(
            'Четыре бита вмещают максимум 15. Сохраняем предел без переполнения. Обновлённый last показывает, что ключ ещё востребован.',
            'Four bits hold up to 15. Cap the count to avoid wrapping. Updating last records continuing demand.',
          )
        : t(
            'Повтор подтверждает спрос. Берём большее из count + 1 и f. Возраст ключа сбрасывается, а его место в очереди сохраняется.',
            'A repeat confirms demand. Take the larger of count + 1 and f. Age resets while the slot stays in place.',
          ),
    )
    if ((s.repeated || s.policy === 'Smooth') && e.prevCount === 15)
      add(
        'sat-hit',
        'sat + 1',
        0.85,
        3,
        'sat ' + change(s.saturated - 1, s.saturated),
        t(
          'Слот уже был на пределе. Отдельно считаем это попадание, чтобы при следующем fit отличить горячие ключи от редких повторов.',
          'The slot was already at its limit. Record this hit separately so the next fit can distinguish hot keys from occasional reuses.',
        ),
      )
  }
  if (e.hit || v) {
    const age = v?.age ?? e.age,
      b = bin(age),
      end = s.history(e.group).ends[b]
    add(
      'interval',
      t('Интервал', 'Interval'),
      0.86,
      1,
      key(v?.key ?? e.key) +
        (s.repeated ? ' · g' + e.group : '') +
        ' · ends[' +
        b +
        '] ' +
        change(end - 1, end) +
        ' · hits +' +
        Number(e.hit) +
        ' · partial +' +
        (age - lower(b) + 1),
      e.hit
        ? t(
            'Дождались повтора. Записываем длительность ожидания и попадание, чтобы оценить пользу хранения ключей такого возраста.',
            'A repeat arrived. Record time spent waiting and a hit to estimate the benefit of keeping keys this age.',
          )
        : t(
            'Ожидание завершилось вытеснением. Учитываем занятое время без попадания, иначе модель переоценила бы пользу ожидания.',
            'Eviction ends the wait. Record time spent without a hit to avoid overestimating the benefit of waiting.',
          ),
    )
  }
  return notes.sort((a, b) => a.at - b.at)
}
