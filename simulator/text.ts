import { scenarios, type Scenario } from './traces.ts'
export let en = false
export const t = (ru: string, english: string) => (en ? english : ru)
// The display family is fixed for the entire trace, independent of the current cache state.
export function families(kind: Scenario, capacity: number) {
  const single = (prefix: string, label: string) => ({
    prefix: (_k: number) => prefix,
    legend: [[prefix, label]],
  })
  const split = (limit: number, first: string, a: string, second: string, b: string) => ({
    prefix: (k: number) => (k <= limit ? first : second),
    legend: [
      [first, a],
      [second, b],
    ],
  })
  const core = Math.floor(capacity / 3)
  const hot = t('горячее ядро', 'hot set')
  switch (kind) {
    case 'scan':
      return split(core, 'H', hot, 'B', t('перебор', 'scan'))
    case 'hot':
      return split(core, 'H', hot, 'R', t('редкие', 'rare'))
    case 'change':
      return split(capacity, 'A', t('первый набор', 'first set'), 'B', t('второй набор', 'second set'))
    case 'memory':
    case 'cmsAge':
    case 'decay':
    case 'rankAge':
      return split(1, 'K', t('наблюдаемый', 'tracked'), 'F', t('фон', 'background'))
    case 'cycle':
      return single('C', t('цикл', 'loop'))
    case 'collision':
      return single('U', t('уникальные', 'unique'))
    case 'random':
      return single('R', t('случайные', 'random'))
    case 'skew':
      return single('S', t('только P0', 'P0 only'))
    case 'custom':
      return single('K', t('своя трасса', 'custom'))
  }
}
let prefix = (k: number) => 'K'
export function selectFamilies(kind: Scenario, capacity: number) {
  const family = families(kind, capacity)
  prefix = family.prefix
  return family.legend
}
export const key = (k: number) => prefix(k) + String(k).padStart(2, '0')
export const pct = (n: number, d: number) =>
  d ? ((100 * n) / d).toFixed(1).replace('.', t(',', '.')) + '%' : '—'
export const fmt = (n: number) => Number(n.toFixed(5)).toString()
const english: typeof scenarios = {
  hot: [
    'Hot keys',
    'Frequent hits raise the slot counter. After warm-up, rare keys compete with a small hot set.',
  ],
  memory: [
    'After eviction',
    'Follow K01. Its return is a miss, but surviving counters can give it a higher initial count.',
  ],
  scan: ['One-time scan', 'A long scan follows warm-up. How many hot keys survive in Hotter and LRU?'],
  cycle: [
    'Oversized loop',
    'The loop covers 1.5 times the capacity. LRU loses keys before the next lap. Hotter can retain part of the set.',
  ],
  change: ['Workload shift', 'The entire hot set changes. High counts for past leaders can slow adaptation.'],
  random: ['Random keys', 'All keys are equally likely. Past frequency is a weak predictor of future hits.'],
  skew: [
    'Partition skew',
    'All requests go to P0. Entries can be evicted while other partitions sit empty. Try a single partition.',
  ],
  collision: [
    'Sketch collisions',
    'New keys may inherit frequency from other keys. This trace has only unique keys. Try a smaller sketch.',
  ],
  cmsAge: [
    'CMS aging',
    'Warm up K01, then set it aside. A different key in the same partition advances its clock through two halvings.',
  ],
  decay: [
    'History decay',
    'Switch from consecutive K01 hits to alternating keys. Watch the weight of short intervals fall over successive epochs.',
  ],
  rankAge: [
    'Age and rank',
    'Leave K01 untouched after the first model refresh. Compare its frequency term and total score at different ages.',
  ],
  custom: ['Custom trace', 'Keys are processed from left to right. Every miss is followed by an insertion.'],
}
export const description = (kind: Scenario) => (en ? english : scenarios)[kind]
const dict: Record<string, string> = {
  'Цвета и буквы': 'Colors & keys',
  'Зачем нужны блоки': 'Why these blocks?',
  'Разогрев K01': 'Warm up K01',
  'Короткие интервалы': 'Short intervals',
  Чередование: 'Alternating keys',
  'Первое деление': 'First halving',
  'Второе деление': 'Second halving',
  Ожидание: 'Waiting',
  'Этапы запроса': 'Request stages',
  'Предыдущий этап': 'Previous stage',
  'Следующий этап': 'Next stage',
  Пояснения: 'Explain',
  'Показывать таблицу у ключа': 'Follow key with table',
  'Схема кэша': 'Cache diagram',
  'Повторить движение': 'Replay this request',
  'Движение запроса': 'Request progress',
  '↑ К симуляции': '↑ Back to simulator',
  'Симулятор кэша': 'Cache simulator',
  Настройки: 'Settings',
  'Как это работает': 'How it works',
  Нагрузка: 'Workload',

  'Окно FIFO': 'FIFO window',
  'Основная область': 'Main region',
  Горячие: 'Hot',
  Пустые: 'Empty',
  'Трасса запросов': 'Request trace',
  Шаг: 'Step',
  Статистика: 'Statistics',
  'Доля попаданий': 'Hit rate',
  'Сравнение с LRU': 'LRU hit rate',
  'Текущий запрос': 'Current request',
  Разбор: 'Walkthrough',
  Прогрев: 'Warm-up',
  'Горячее ядро': 'Hot set',
  'Равномерный поток': 'Uniform traffic',
  Круг: 'Lap',
  Набор: 'Set',
  Перебор: 'Scan',
  'Возврат к ядру': 'Back to hot set',
  'Только P0': 'P0 only',
  'Уникальные ключи': 'Unique keys',
  Заполнение: 'Filling',
  'Конкурс за место': 'Competition',
  'Возврат K01': 'K01 returns',
  'Повторные обращения': 'Reuses',
  'Своя трасса': 'Custom trace',
  'Первое вытеснение': 'First eviction',
  'Переход в основную область': 'Promotion to main',
  'Деление счётчиков': 'Counters halved',
  'Пересчёт модели': 'Model update',
  'Предел count': 'Slot count limit',
  'Два вида старения': 'Both aging events',
  'Ложная частота': 'False frequency',
  'Возврат со следом': 'Return with history',
  'Преимущество Hotter': 'Hotter wins',
  'Преимущество LRU': 'LRU wins',
  'Редактировать трассу': 'Edit trace',
  'Шаг назад (←)': 'Step back (←)',
  'Шаг вперёд (→)': 'Step forward (→)',
  'Сбросить к началу': 'Reset to start',
  'К концу трассы': 'End of trace',

  'Управление симуляцией': 'Playback controls',
  Скорость: 'Speed',
  'Скорость воспроизведения': 'Playback speed',
  'Перейти к событию': 'Jump to event',
  'Шаг трассы': 'Trace step',
  Партиция: 'Partition',
  Закрыть: 'Close',
  'Доля попаданий за последние 32 запроса': 'Hit rate over the last 32 requests',
  'Слоты кэша по партициям. Выберите слот для просмотра данных. Те же данные доступны в таблице ниже.':
    'Slots by partition. Select a slot to inspect it or use the table below.',
}
export function translate(s: string): string {
  if (!en) return s
  if (dict[s]) return dict[s]
  return s
    .split(' · ')
    .map((v) => dict[v] ?? v.replace(/^[А-Яа-яёЁ]+/, (k) => dict[k] ?? k))
    .join(' · ')
}
const update: (() => void)[] = []
export function language(value: boolean) {
  en = value
  document.documentElement.lang = en ? 'en' : 'ru'
  document.title = 'Hotter · ' + translate('Симулятор кэша')
  if (!update.length) {
    document.querySelectorAll('body *:not(script)').forEach((el) => {
      el.childNodes.forEach((n) => {
        const s = n.textContent ?? ''
        if (n.nodeType === 3 && dict[s.trim()])
          update.push(() => (n.textContent = s.replace(s.trim(), translate(s.trim()))))
      })
      for (const attr of ['title', 'aria-label']) {
        const s = el.getAttribute(attr)
        if (s) update.push(() => el.setAttribute(attr, translate(s)))
      }
    })
  }
  update.forEach((fn) => fn())
  for (const id of ['ru', 'en'])
    document.getElementById(id)!.setAttribute('aria-pressed', String((id === 'en') === en))
}
