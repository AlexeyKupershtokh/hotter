import type { Shard } from './model.ts'
import { explain } from './teaching.ts'
import { t } from './text.ts'

// Match hover regions to the same entries used by the keyboard-accessible guide.
export function topic(x: number, detail: string) {
  if (x < 110) return 'request'
  if (x < 196) return 'shard'
  if (x < 307) return 'head'
  if (x < 412) return 'fifo'
  if (x < 714) return 'main'
  if (x < 994) return /вытеснен|evicted/.test(detail) ? 'trace' : x < 913 ? 'cms' : 'addresses'
  if (x < 1208) return ['ends', 'hits', 'partial', 'value'].find((n) => detail.includes(n)) ?? 'history'
  if (x < 1348)
    return ['q', 'guard', 'sat', 'boost', 'protect'].find((n) => detail.startsWith(n + ' ')) ?? 'rank'
  return 'chart'
}

export function reasons(): Record<string, string> {
  return {
    request: t(
      'Двойной учёт промаха при поиске и вставке завысил бы популярность разовых ключей.',
      'Counting a miss at both lookup and insertion would inflate the popularity of one-off keys.',
    ),
    shard: t(
      'Чтобы запросы к разным частям кэша не мешали друг другу, данные и часы разделены. При перекосе одна партиция может переполниться, пока другие пустуют.',
      'Independent data and clocks keep unrelated requests from interfering. With skew, one partition can fill while others sit idle.',
    ),
    head: t(
      'Полный просмотр слотов дорог. head сразу даёт точку входа, а next позволяет найти нужный ключ даже при совпадении хешей.',
      'Scanning all slots is expensive. Each head gives a starting point and next resolves collisions without losing keys.',
    ),
    fifo: t(
      'Разовый перебор мог бы вытеснить горячие ключи. Окно даёт новичку время собрать повторы до конкурса за место в Main.',
      'A scan could displace hot keys. The window gives a newcomer time to collect hits before competing for Main.',
    ),
    main: t(
      'Полезный ключ может долго ждать следующего обращения. Main позволяет ему пережить поток новинок, если его ранг достаточно высок.',
      'A useful key may wait a long time between requests. A high rank can keep it in Main through a stream of newcomers.',
    ),
    cms: t(
      'После вытеснения исчезает count. Скетч сохраняет примерную частоту без отдельной записи на каждый встреченный ключ.',
      'Eviction loses the slot count. The sketch retains approximate frequency without a record for every key ever seen.',
    ),
    addresses: t(
      'Один занятый адрес мог бы сделать новичка «горячим». Минимум по четырём адресам уменьшает влияние чужих обращений.',
      'One busy address could make a newcomer look hot. Taking the minimum across four addresses reduces interference.',
    ),
    trace: t(
      'Как увидеть, что осталось от ключа после вытеснения? Фиолетовые рамки отмечают его адреса даже при нулевых значениях.',
      'What survives eviction? Purple outlines mark the old addresses even when their values reach zero.',
    ),
    history: t(
      'Два ключа с равным count могут возвращаться с разной задержкой. Общая история помогает оценить, стоит ли ещё ждать.',
      'Keys with equal counts can have different reuse delays. Shared history helps decide whether waiting is worthwhile.',
    ),
    ends: t(
      'Если учитывать только удачные ожидания, модель переоценит пользу хранения. ends учитывает и прерванные ожидания.',
      'Learning only from successful waits would overestimate retention benefits. Ends also records waits cut short by eviction.',
    ),
    hits: t(
      'Конец ожидания не всегда приносит пользу. hits отделяет реальные повторные обращения от вытеснений.',
      'A wait can end without a benefit. Hits separates actual reuses from evictions.',
    ),
    partial: t(
      'Интервал может закончиться посередине широкой корзины. Если засчитать её целиком, время ожидания окажется завышено.',
      'A wait may end halfway through a wide bin. Counting the whole bin would overstate time spent waiting.',
    ),
    value: t(
      'Десять попаданий за сто тактов полезнее десяти за тысячу. value сопоставляет выигрыш с временем, пока занят слот.',
      'Ten hits in a hundred ticks are worth more than ten in a thousand. Value relates the benefit to the time a slot stays occupied.',
    ),
    rank: t(
      'Когда места нет, нужно выбрать, кто уйдёт. Ранг объединяет частоту, давность и опыт ожидания других ключей.',
      'When space runs out, rank combines frequency, recency and prior waits to decide which entry to evict.',
    ),
    q: t(
      'Короткая серия промахов не должна резко менять важность возраста. Сглаживание даёт последнему отрезку только ⅛ веса.',
      'A brief run of misses should not abruptly change the age penalty. Smoothing gives the latest window only ⅛ of the weight.',
    ),
    guard: t(
      'В длинном цикле многие ключи возвращаются через похожий интервал. Слишком большой вес этого сигнала может вызвать постоянную смену резидентов.',
      'In long loops many keys return after similar waits. Overweighting that signal can cause constant churn.',
    ),
    boost: t(
      'Старый лидер с большим count может удерживать слот после смены нагрузки. boost ускоряет потерю этого преимущества.',
      'Past leaders with high counts may linger after a workload shift. Boost speeds up the loss of that advantage.',
    ),
    sat: t(
      'При count = 15 новые попадания уже не видны в счётчике слота. sat сохраняет этот сигнал для настройки защиты.',
      'At count 15 the slot cannot record more hits. The sat statistic preserves this signal for tuning protection.',
    ),
    protect: t(
      'При повторяющемся переборе новички могут непрерывно вытеснять друг друга. Adaptive умеет ограничивать их доступ в Main.',
      'On repeated scans newcomers can continually displace each other. Adaptive can restrict access to Main.',
    ),
    chart: t(
      'Средняя частота скрывает разницу между большим числом разовых ключей и группой лидеров. Столбцы показывают обе группы.',
      'An average hides the difference between one-off keys and a cluster of leaders. The bars reveal both groups.',
    ),
  }
}
export function catalog(s: Shard) {
  const why = reasons()
  const items: [string, number, string?][] = [
    ['request', 40],
    ['shard', 150],
    ['head', 240],
    ['fifo', 350],
    ['main', 500],
    ['cms', 800],
    ['addresses', 950],
    ['trace', 800, 'evicted'],
    ['history', 1050],
    ...['ends', 'hits', 'partial', 'value'].map((n): [string, number, string] => [n, 1050, n]),
    ['rank', 1250],
    ...['q', 'guard', 'boost', 'sat', 'protect'].map((n): [string, number, string] => [n, 1250, n + ' ']),
    ['chart', 1400],
  ]
  const entries = items.map(([id, x, detail]) => {
    const [name, how] = explain(x, detail ?? '', s)
    return [
      id === 'rank' || x !== 1250
        ? name
        : id +
          ' · ' +
          (id === 'protect' ? 'Adaptive' : id === 'q' ? t('все политики', 'all policies') : 'Hotter / Smooth'),
      why[id],
      how,
    ]
  })
  entries.splice(
    5,
    0,
    [
      'count · last',
      t(
        'Одного времени последнего запроса мало, чтобы отличить постоянного лидера от случайного новичка.',
        'Last access alone cannot distinguish a regular favorite from a random newcomer.',
      ),
      t(
        'count хранит частоту в слоте. В Hotter при паузе больше ⌊C/16⌋ прибавляем 1, затем учитываем максимум с оценкой скетча. Предел равен 15. last хранит время последнего обращения. Возраст равен t − last. Деление CMS не уменьшает count.',
        'Hotter adds 1 only after a gap above floor(C/16), then takes the larger of this count and the sketch estimate, capped at 15. The last field records access time. Age is t − last. Halving CMS leaves count intact.',
      ),
    ],
    [
      t('Выборка и штраф d', 'Sampling and penalty d'),
      t(
        'Проверять каждый слот при каждом вытеснении дорого.',
        'Comparing every entry on every eviction is expensive.',
      ),
      t(
        'Кандидат из FIFO получает штраф d. Если он не проиграл сразу, сравниваем его с 15 позициями Main, возможны повторы. Уходит наименьший ранг среди проверенных. Ещё более слабый ключ может остаться вне выборки.',
        'The FIFO candidate pays penalty d. Unless rejected immediately, it competes against 15 Main samples, with repeats possible. The lowest tested rank leaves. A weaker key can escape sampling.',
      ),
    ],
  )
  entries.push(
    [
      'S · X',
      t(
        'Похожие интервалы могут означать как длинный цикл, так и повторные обращения к горячим ключам.',
        'Similar intervals may reflect a long cycle or recurring hits on hot keys.',
      ),
      t(
        'S измеряет концентрацию попаданий в корзинах длинных интервалов. В Hotter и Smooth X показывает долю попаданий при полном count. Чем выше X, тем слабее guard при том же S.',
        'S measures how hits cluster in long interval bins. In Hotter and Smooth, X measures the share of hits at full count. Higher X reduces guard at the same S.',
      ),
    ],
    [
      'Hotter · LRU',
      t(
        'По одному проценту попаданий трудно понять, помогает ли учёт частоты.',
        'A hit rate alone cannot show whether frequency helps.',
      ),
      t(
        'Симулятор подаёт те же запросы глобальному LRU той же ёмкости. LRU вытесняет ключ, к которому дольше всего не обращались. При сравнении учитывайте и влияние партиций Hotter.',
        'The simulator also feeds each request to a global LRU of equal capacity. LRU evicts the least recently used key. Partitioning also affects the comparison.',
      ),
    ],
  )
  return entries
}
