import { catalog } from './purpose.ts'
import { Flow } from './flow.ts'
import { defaults, type Config } from './model.ts'
import { generate, Replay, scenarios, moments, type Scenario } from './traces.ts'
import { description, key, language, t, translate, selectFamilies } from './text.ts'
import { stops, stage } from './teaching.ts'
import { detail, tabs } from './detail.ts'
import { lessons } from './lessons.ts'
import { icon } from './icons.ts'

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T
const select = (id: string) => $<HTMLSelectElement>(id)
const html = (id: string, s: string) => ($(id).innerHTML = s)
const click = (id: string, fn: () => void) => ($(id).onclick = fn)
const modal = $<HTMLDialogElement>('modal')
const seek = $<HTMLInputElement>('seek')

const flow = new Flow()
const interval = () => (flow.notes ? 12600 : 1950)
flow.pause = pause
flow.finished = () => syncPlay()
function resizeFlow() {
  const sheet = $('flow')

  const timeline = document.querySelector<HTMLElement>('.timeline')!
  sheet.style.height =
    Math.max(
      290,
      window.innerHeight - (sheet.getBoundingClientRect().top + window.scrollY) - timeline.offsetHeight - 22,
    ) + 'px'
}
window.addEventListener('resize', resizeFlow)
let cfg = { ...defaults },
  kind: Scenario = 'hot',
  custom = [1, 2, 3, 1, 4, 1, 2]
let run: Replay,
  all: Replay,
  tab = 0,
  pinned = -1,
  slot: number | undefined,
  counter: number | undefined
let lesson = -1,
  guide: ReturnType<typeof lessons>,
  marks: ReturnType<typeof moments>
let playing = false,
  timer = 0
const part = () => (pinned >= 0 ? pinned : (run.last?.shard ?? 0))
const total = () => run.trace.keys.length
const option = (v: string | number, name: string) => '<option value="' + v + '">' + name + '</option>'
document
  .querySelectorAll<HTMLElement>('[data-icon]')
  .forEach((el) => el.insertAdjacentHTML('afterbegin', icon(el.dataset.icon!)))

function init(step = 0, walk = false) {
  pause()
  run = new Replay(cfg, generate(kind, cfg, custom))
  all = new Replay(cfg, run.trace).seek(total())
  flow.timeline = all
  tab = 0
  lesson = -1
  marks = moments(all)
  seek.max = String(total())
  html('length', String(total()))
  html('ticks', marks.map(([i]) => '<i style="left:' + (100 * i) / total() + '%"></i>').join(''))

  pinned = -1
  slot = undefined
  counter = undefined
  labels()
  if (walk) showLesson(0)
  else go(step)
}
function labels() {
  html(
    'families',
    selectFamilies(kind, cfg.capacity)
      .map(([prefix, label]) => '<b>' + prefix + '</b> ' + label)
      .join(' · '),
  )
  html(
    'scenario',
    Object.keys(scenarios)
      .map((k) => option(k, description(k as Scenario)[0]))
      .join(''),
  )
  select('scenario').value = kind
  html(
    'moment',
    option('', t('События', 'Events')) +
      marks.map(([i, s]) => option(i, '#' + i + ' · ' + translate(s))).join('') +
      option(total(), t('Итоги', 'Results')),
  )
  html(
    'partition',
    option(-1, t('Авто', 'Auto')) + run.model.shards.map((_, i) => option(i, 'P' + i)).join(''),
  )
  select('partition').value = String(pinned)
  guide = lessons(kind, cfg, run.trace)

  syncPlay()
}
function syncPlay() {
  html(
    'play',
    icon(playing || flow.frame ? 'pause' : 'play') +
      (playing || flow.frame
        ? t('Пауза', 'Pause')
        : run && run.step === total()
          ? t('Заново', 'Replay')
          : t('Запуск', 'Play')),
  )
}
function pause() {
  window.clearTimeout(timer)
  flow.freeze()
  playing = false
  syncPlay()
}
function play() {
  if (playing || flow.frame) {
    pause()
    return
  }
  if (run.step === total() && flow.progress === 1) go(0)
  lesson = -1
  showGuide()
  playing = true
  const ms = interval() / parseFloat(select('speed').value)
  function advance() {
    go(run.step + 1, true)
    if (playing) timer = window.setTimeout(advance, ms)
  }
  if (flow.progress < 1 && run.last) {
    syncPlay()
    flow.resume(ms * 0.97)
    timer = window.setTimeout(advance, ms * (1 - flow.progress))
  } else advance()
}
function go(n: number, auto = false, guided = false) {
  if (!auto || n >= total()) pause()
  if (!guided) lesson = -1
  const animate = run.step + 1 === n || guided || (run.step > 0 && n > run.step && !seek.matches(':active'))
  slot = counter = undefined
  run.seek(Math.max(0, Math.min(n, total())))
  render(animate)
}
function render(animate = false) {
  const step = run.step
  seek.value = String(step)
  seek.style.setProperty('--pos', (100 * step) / total() + '%')
  html('step', String(step))
  html('phase', translate(run.trace.phases.findLast(([n]) => step >= n)?.[1] ?? t('Начало', 'Start')))
  for (const id of ['back', 'reset', 'next', 'end'])
    $<HTMLButtonElement>(id).disabled = id === 'back' || id === 'reset' ? !step : step === total()
  if (!playing) syncPlay()
  showGuide()
  tape()
  resizeFlow()
  const ms = interval() / parseFloat(select('speed').value)
  flow.render(run, animate ? ms * 0.97 : 0)
  syncPlay()
  inspect()
}
function tape() {
  const width = $('tape').clientWidth
  const len = Math.max(1, Math.floor(width / (run.trace.keys.some((k) => k >= 1000) ? 62 : 50)))
  const start = Math.max(0, Math.min(total() - len, run.step - 1 - Math.floor(len / 2)))
  html(
    'tape',
    run.trace.keys
      .slice(start, start + len)
      .map((k, i) => {
        const n = start + i + 1,
          ev = run.events[n - 1]
        return (
          '<button class="' +
          (n === run.step ? 'current' : ev ? (ev.hit ? 'hit' : 'miss') : '') +
          '" data-step="' +
          n +
          '" title="#' +
          n +
          (ev ? (ev.hit ? ' HIT' : ' MISS') : '') +
          '">' +
          key(k) +
          '</button>'
        )
      })
      .join(''),
  )
}
function inspect() {
  const id = part()
  select('partition').options[0].textContent = t('Авто', 'Auto') + ' · P' + (run.last?.shard ?? 0)
  select('partition').value = String(pinned)
  html(
    'tabs',
    tabs()
      .map(
        (name, i) =>
          '<button data-tab="' +
          i +
          '" aria-pressed="' +
          (i === tab) +
          '">' +
          icon(['cube', 'grid', 'bars', 'reset', 'log'][i]) +
          name +
          '</button>',
      )
      .join(''),
  )
  const scroll = $('detail').querySelector('.cellgrid')?.scrollTop ?? 0
  html('detail', detail(run, id, tab, all, slot, counter))
  // Keep the inspected row visible, including slots beyond the first screen.
  const selected = $('detail').querySelector<HTMLElement>('tr.focus')
  const container = selected?.closest<HTMLElement>('.scroll')
  if (container && selected && (tab !== 0 || slot !== undefined)) {
    const offset = selected.getBoundingClientRect().top - container.getBoundingClientRect().top
    container.scrollTop = Math.max(0, offset - container.clientHeight / 2)
  }
  if (counter !== undefined && tab === 1) $('detail').querySelector('.cellgrid')!.scrollTop = scroll
}
function showGuide() {
  const box = $('lesson')
  box.hidden = lesson < 0
  requestAnimationFrame(resizeFlow)
  $('guide').setAttribute('aria-pressed', String(!box.hidden))
  if (box.hidden) return
  const l = guide[lesson]
  html(
    'lesson',
    `<div class="row"><b>${lesson + 1} / ${guide.length}</b><p>${l.text} <button data-tab="${l.tab}">${tabs()[l.tab]} ↘</button></p>
    <div class="row mini"><button class="outlined icon" id="prevLesson" ${lesson ? '' : 'disabled'} aria-label="${t('Назад', 'Back')}">←</button>
    <button class="outlined" id="nextLesson">${lesson === guide.length - 1 ? t('Готово', 'Done') : t('Далее →', 'Next →')}</button><button id="exitLesson" class="icon" aria-label="${t('Закрыть', 'Close')}">${icon('close')}</button></div></div>`,
  )
  click('prevLesson', () => showLesson(lesson - 1))
  click('nextLesson', () => showLesson(lesson + 1))
  click('exitLesson', () => showLesson(-1))
}
function showLesson(i: number) {
  if (i < 0 || i >= guide.length) {
    lesson = -1
    showGuide()
    return
  }
  lesson = i
  tab = guide[i].tab
  pinned = -1
  go(guide[i].step, false, true)
}
function openDetail() {
  $('inspector').scrollIntoView({ behavior: 'smooth', block: 'start' })
}
function chooseSlot(id: number, i: number) {
  pause()
  pinned = id
  slot = i
  counter = undefined
  tab = 0
  render()
  openDetail()
}

document.addEventListener('click', (ev) => {
  const el = (ev.target as HTMLElement).closest<HTMLElement>(
    '[data-step],[data-part],[data-slot],[data-tab],[data-counter]',
  )
  if (!el) return
  const d = el.dataset
  if (d.step !== undefined) {
    if (el.matches('.previous')) {
      tab = 3
      pinned = -1
    }
    go(+d.step)
    if (el.closest('#detail')) window.scrollTo({ top: 0, behavior: 'smooth' })
  } else if (d.part !== undefined) {
    pinned = +d.part
    slot = counter = undefined
    render()
  } else if (d.slot !== undefined) chooseSlot(part(), +d.slot)
  else if (d.counter !== undefined) {
    pause()
    counter = +d.counter
    inspect()
  } else if (d.tab !== undefined) {
    if (el.closest('#lesson,#event')) {
      pinned = -1
      slot = undefined
      pause()
      openDetail()
    }
    tab = +d.tab
    counter = undefined
    render()
  }
})
click('again', () => {
  pause()
  if (run.step) flow.render(run, interval() / parseFloat(select('speed').value))
  else go(1)
  syncPlay()
})
click('showNotes', () => {
  const wasPlaying = playing
  pause()
  flow.notes = !flow.notes
  $('showNotes').setAttribute('aria-pressed', String(flow.notes))
  if (wasPlaying) play()
  else if (flow.notes && run.step && flow.progress === 1) flow.jump(stops[0])
  else flow.draw()
})
for (const [id, d] of [
  ['prevStage', -1],
  ['nextStage', 1],
] as const) {
  click(id, () => {
    pause()
    if (!run.last) {
      go(1)
      pause()
      flow.jump(stops[0])
      return
    }
    pause()
    const v = Number(flow.scrub.value) / 1000
    const to = v === 1 ? (d < 0 ? 6 : 0) : Math.max(0, stage(v) + d)
    flow.jump(stops[to] ?? 1)
  })
}
click('top', () => window.scrollTo({ top: 0, behavior: 'smooth' }))
click('reset', () => go(0))
click('play', play)
click('back', () => go(run.step - 1))
click('next', () => go(run.step + 1))
click('end', () => go(total()))
click('guide', () => showLesson(lesson < 0 ? 0 : -1))
for (const id of ['ru', 'en'])
  click(id, () => {
    const selectedEvent = flow.selectedEvent
    const moving = !!flow.frame
    const fraction = Number(flow.scrub.value) / 1000
    language(id === 'en')
    labels()
    render()
    if (fraction < 1) {
      flow.progress = fraction
      if (moving) flow.resume((interval() * 0.97) / parseFloat(select('speed').value))
      else if (selectedEvent) flow.selectEvent(selectedEvent)
      else flow.draw()
      syncPlay()
    }
  })
select('scenario').onchange = () => {
  const next = select('scenario').value as Scenario
  if (next === 'custom') {
    select('scenario').value = kind
    editor(custom)
    return
  }
  kind = next
  init(0, true)
}
select('moment').onchange = () => {
  if (select('moment').value) go(+select('moment').value)
  select('moment').value = ''
}
select('partition').onchange = () => {
  pinned = +select('partition').value
  slot = counter = undefined
  render()
}
select('speed').onchange = () => {
  if (playing) {
    pause()
    play()
  } else if (flow.frame) {
    pause()
    flow.resume(interval() / parseFloat(select('speed').value))
    syncPlay()
  }
}
seek.oninput = () => go(+seek.value)
document.onkeydown = (e) => {
  if (modal.open) return
  if (e.key === 'Escape') flow.clearHint()
  if ((e.target as HTMLElement).matches('input,select,textarea') || e.ctrlKey || e.metaKey || e.altKey) return
  if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
    e.preventDefault()
    go(run.step + (e.key === 'ArrowRight' ? 1 : -1))
  }
  if (e.code === 'Space' && !(e.target as HTMLElement).matches('button')) {
    e.preventDefault()
    play()
  }
}
new ResizeObserver(() => {
  if (run) tape()
}).observe($('tape'))
function dialog(title: string, content: string) {
  pause()
  html('title', title)
  html('content', content)
  modal.showModal()
}
click('close', () => modal.close())
click('edit', () => editor(run.trace.keys))
function editor(keys: number[]) {
  dialog(
    t('Своя трасса', 'Custom trace'),
    `<form id="form"><label>${t('До 5 000 ключей от 0 до 9999. Разделяйте пробелами или запятыми.', 'Up to 5,000 keys from 0 to 9999. Separate with spaces or commas.')}<textarea rows="7" required id="keys">${keys.join(' ')}</textarea></label>
  <div id="error" role="alert" class="miss"></div><button class="primary">${t('Загрузить трассу', 'Load trace')}</button></form>`,
  )
  $('form').onsubmit = (e) => {
    e.preventDefault()
    const parts = $<HTMLTextAreaElement>('keys')
      .value.trim()
      .split(/[\s,;]+/)
    if (parts.length > 5000 || parts.some((x) => !/^k?\d{1,4}$/i.test(x))) {
      html('error', t('Проверьте длину трассы и формат ключей.', 'Check the trace length and key format.'))
      return
    }
    custom = parts.map((v) => Number(v.replace(/^k/i, '')))
    kind = 'custom'
    modal.close()
    init()
  }
}
function settings(c: Config) {
  const field = (name: keyof Config, label: string, choices: (number | string)[]) =>
    '<label>' +
    label +
    '<select name="' +
    name +
    '">' +
    choices
      .map((v) => option(v, v === 0 ? t('Авто', 'Auto') : v === 'WaitRank2' ? 'WaitRankV2' : String(v)))
      .join('') +
    '</select></label>'
  dialog(
    t('Настройки модели', 'Model settings'),
    `<form id="form"><div class="formgrid">
    ${field('policy', t('Политика', 'Policy'), ['Hotter', 'Smooth', 'Adaptive', 'Lite+', 'WaitRank2'])}
    ${field('capacity', t('Всего слотов', 'Total slots'), [8, 16, 24, 32, 48, 64, 96])}
    ${field('shards', t('Партиции', 'Partitions'), [1, 2, 4])}
    ${field('window', t('Слоты FIFO на партицию', 'FIFO slots per partition'), [0, 1, 2, 3, 4])}
    ${field('counters', t('Счётчики на слот', 'Counters per slot'), [0, 4, 8, 16, 32, 64])}
    ${field('refresh', t('Пересчёт рангов каждые', 'Rank update interval'), [0, 8, 16, 32, 64, 128, 256])}
    ${field('period', t('Деление счётчиков каждые', 'Counter halving interval'), [0, 8, 16, 32, 64, 96, 128, 256, 512])}
    <label>Seed<input name="seed" type="number" required min="0" max="999999" value="${c.seed}"></label></div>
    <small>${t('В режиме «Авто» у Smooth 16 счётчиков на слот, у остальных политик 32. Размер FIFO равен max(1, ⌊ёмкость партиции / 100⌋). При этих размерах это один слот FIFO, пересчёт раз в 128 событий модели партиции, деление через 8 × её ёмкость. При применении трасса перезапустится.', 'Auto selects 16 counters per slot for Smooth and 32 for the other policies. The FIFO size is max(1, floor(partition capacity / 100)), giving one FIFO slot at this scale, a refresh every 128 local policy events and halving every 8 × partition capacity. Applying restarts the trace.')}</small>
    <div id="error" role="alert" class="miss"></div><div class="row"><button type="button" id="defaults" class="outlined">${t('По умолчанию', 'Defaults')}</button><div class="grow"></div><button class="primary">${t('Применить', 'Apply')}</button></div></form>`,
  )
  const form = $<HTMLFormElement>('form')
  for (const field of form.querySelectorAll('select')) field.value = String(c[field.name as keyof Config])
  click('defaults', () => settings(defaults))
  form.onsubmit = (e) => {
    e.preventDefault()
    const next = Object.fromEntries(
      [...new FormData(form)].map(([k, v]) => [k, k === 'policy' ? v : Number(v)]),
    ) as unknown as Config
    if (next.window > next.capacity / next.shards) {
      html('error', t('Окно больше партиции.', 'Window exceeds partition size.'))
      return
    }
    cfg = next
    modal.close()
    init(0, lesson >= 0)
  }
}
click('settings', () => settings(cfg))
click('purposes', () => {
  const items = catalog(run.model.shards[part()])
  dialog(
    t('Зачем нужны блоки', 'Why these blocks?'),
    '<div class="catalog">' +
      items
        .map(
          ([title, why, how], i) =>
            '<details name="block" ' +
            (i === 0 ? 'open' : '') +
            '><summary>' +
            title +
            '</summary><p class="why">' +
            why +
            '</p><p>' +
            how +
            '</p></details>',
        )
        .join('') +
      '</div>',
  )
})
click('colors', () => {
  const row = (col: string, title: string, body: string) =>
    '<p class="swatch"><i style="background:' +
    col +
    '"></i><span><b>' +
    title +
    '</b> ' +
    body +
    '</span></p>'
  dialog(
    t('Цвета и буквы', 'Colors & keys'),
    '<div class="keyLegend">' +
      $('families').innerHTML +
      '</div><p>' +
      t(
        'Буква показывает семейство в этой нагрузке. Номер — исходный ключ. Например, ',
        'The letter identifies the workload family. The number is the original key. For example, ',
      ) +
      key(run.trace.keys[0]) +
      ' = ' +
      run.trace.keys[0] +
      t(
        '. Буква сохраняется при перемещениях и не влияет на хеш.',
        '. Moving a key keeps its prefix. Hashing uses only the number.',
      ) +
      '</p>' +
      '<h3>' +
      t('Слоты и частоты', 'Slots and counts') +
      '</h3>' +
      row(
        '#ff985c',
        'FIFO',
        t(
          'Оранжевая заливка у всех слотов окна при любом count. Треугольник показывает курсор.',
          'Orange fill marks every window slot regardless of count. The triangle marks the cursor.',
        ),
      ) +
      row(
        '#98baff',
        'Main · 1–4',
        t('Голубые слоты содержат ключи с небольшим count.', 'Blue slots hold keys with low counts.'),
      ) +
      row(
        '#56e9bd',
        'Main · 5–15',
        t(
          'Мятный выделяет высокий count. Порог 5 нужен только для наглядности. Справа та же шкала включает и FIFO.',
          'Mint highlights high counts. The threshold of 5 is visual only. The chart on the right includes FIFO too.',
        ),
      ) +
      row(
        '#fff',
        t('Белая рамка', 'White outline'),
        t(
          'Активный слот, ключ под наблюдением или выделенная группа. Золотые рамки показывают кандидатов, оранжевые — цепочку поиска.',
          'Active slot, tracked key or selected group. Gold borders mark candidates and orange marks the lookup chain.',
        ),
      ) +
      '<h3>' +
      t('Скетч и интервалы', 'Sketch and intervals') +
      '</h3>' +
      row(
        'linear-gradient(90deg,#263548,#56e9bd)',
        'CMS',
        t(
          'Тёмный означает ноль. Чем ярче зелёный, тем больше счётчик. Оранжевый при делении отмечает изменённые ячейки.',
          'Dark means zero. Brighter green indicates larger counters. Orange during halving marks changed cells.',
        ),
      ) +
      row(
        '#cf9bff',
        t('След', 'Trace'),
        t(
          'Фиолетовые рамки отмечают адреса вытесненного ключа, белые — наблюдаемого. Линии от четырёх адресов показывают ячейки запроса.',
          'Purple outlines mark an evicted key’s addresses, white marks a tracked key. Lines connect the four addresses to their cells.',
        ),
      ) +
      row(
        'linear-gradient(#98baff 25%,#56e9bd 25% 50%,#ffc079 50% 75%,#cf9bff 75%)',
        t('Интервалы', 'Intervals'),
        t(
          'Голубой — ends, мятный — hits, жёлтый — partial, фиолетовый — value. Оранжевый выделяет текущую корзину.',
          'Blue is ends, mint is hits, yellow is partial and purple is value. Orange marks the current bin.',
        ),
      ) +
      '<h3>' +
      t('Движение ключей', 'Key movement') +
      '</h3><p>' +
      t(
        'Поиск начинается оранжевым. После проверки мятный путь означает попадание, оранжевый — промах. Мятный пунктир ведёт из FIFO в Main, фиолетовый отмечает вытеснение и запись интервала.',
        'Lookup starts in orange. After lookup a mint path indicates a hit and orange indicates a miss. Mint dashes lead from FIFO to Main. Purple marks eviction and interval recording.',
      ) +
      '</p><h3>' +
      t('Лента запросов', 'Request tape') +
      '</h3>' +
      row('#50e5b2', 'HIT', t('Попадание.', 'Key found.')) +
      row('#ff887d', 'MISS', t('Промах.', 'Key absent.')) +
      row(
        '#ff864f',
        t('Текущий шаг', 'Current step'),
        t('Серые ключи ещё не обработаны.', 'Gray keys are upcoming.'),
      ),
  )
})
click('help', () =>
  dialog(
    t('Как это работает', 'How it works'),
    t(
      `<h3>Начните с разбора</h3><p>Страница открывается на шаге 595 после прогрева. Выберите нагрузку или нажмите «Разбор» для пошагового объяснения. Стрелки ← и → двигают трассу, пробел запускает и ставит на паузу. Карандаш открывает редактор ключей.</p>
  <h3>Как читать схему</h3><p>Каждая строка — отдельная партиция. Нажмите ↻ рядом с коротким ползунком для повтора одного запроса. Передвигайте ползунок, чтобы рассмотреть его по частям. В head слева указан индекс, справа — указатель на слот плюс один. В скетче четыре строки показывают адреса и значения последнего запроса партиции. Фиолетовая рамка отмечает позиции последнего вытесненного ключа, которого ещё нет в кэше. Его имя берётся из журнала симулятора. Первые 32 корзины истории показаны крупнее. Наведите курсор на ячейку или нажмите её.</p><h3>Пояснения</h3><p>Под схемой нажмите на событие, чтобы остановиться на нём и увидеть, почему изменились значения. Кнопка «Зачем нужны блоки» открывает справочник. Кнопки ‹ и › останавливают запрос на соседнем этапе. Короткий ползунок позволяет изучить отдельный переход. Кнопка «Пояснения» включает или скрывает таблицу, которая следует за ключом. Общие итоги и таблицы под схемой показывают состояние после всего запроса.</p><h3>Где частота ключа?</h3><p>У записи есть собственный count от 1 до 15. Hotter ведёт две истории. Метка 0 обозначает группу после вставки, 1 — после повтора с паузой больше max(1, ⌊W/4⌋), где W — размер окна. Обе таблицы видны на вкладке «История». Столбцы справа показывают распределение count по занятым слотам. Их вычисляет симулятор.</p>
  <h3>Hotter standalone</h3><p>Один запрос — GetIfPresent и Set при промахе. При заполнении кандидат из окна конкурирует с выборкой резидентов. Скетч помнит приблизительную частоту даже после удаления. Возвраты считает отдельный журнал симулятора.</p>
  <h3>Что сравниваем</h3><p>Процент попаданий рассчитан с начала трассы. LRU использует всю ёмкость без разбиения.</p>
  <p>Исполнение последовательное, значение равно ключу. Вместо случайного Go maphash используется воспроизводимый 64-битный хеш. Блокировки и параллельные загрузки не моделируются.</p>`,
      `<h3>Start with a walkthrough</h3><p>The initial view shows step 595 after warm-up. Choose a workload or click Walkthrough for a guided replay. Use ← and → to step, space to play or pause. The pencil opens the trace editor.</p>
  <h3>Reading the flow</h3><p>Each row is one partition. Press ↻ beside the short slider to replay one request. Drag that slider to inspect each stage. Each head cell shows an index and a one-based slot pointer. The sketch shows the last four addresses and values for the partition. Purple outlines follow the last evicted key still absent, identified by the replay log. The first 32 history bins are enlarged. Hover or click a cell to inspect.</p><h3>Step through a request</h3><p>Select an event below the diagram to pause there and see why values changed. Open “Why these blocks?” for a guide to the structures. Use ‹ and › to pause at each stage. Explain toggles the table following the key. Totals and the inspector below the diagram show the completed request.</p><h3>Where is frequency stored?</h3><p>Each slot stores a count of 1 to 15. Hotter tracks two histories. Group 0 starts at insertion. A hit after a gap above max(1, floor(W/4)) moves the key to group 1, where W is the window size. See both tables in History. The simulator computes the rightmost chart from occupied slots.</p>
  <h3>Hotter standalone</h3><p>Each request calls GetIfPresent and, on a miss, Set. When full, the window candidate competes against sampled residents. The sketch retains approximate frequency after eviction. The simulator logs exact returns separately.</p>
  <h3>Comparison</h3><p>The percentage covers the full replay so far. LRU uses the same capacity without partitioning.</p>
  <p>Execution is sequential. Values equal keys. A repeatable 64-bit hash replaces randomized Go maphash. Locks and concurrent loads are outside this simulation.</p>`,
    ),
  ),
)
// Stable deep links for sharing a generated scenario or a walkthrough stop.
const query = new URLSearchParams(location.search)
language(query.get('lang') === 'en')
const requested = query.get('scenario')
if (requested && requested !== 'custom' && Object.hasOwn(scenarios, requested)) {
  kind = requested as Scenario
  init()
  const stop = Number(query.get('lesson'))
  showLesson(Number.isInteger(stop) && stop > 0 && stop <= guide!.length ? stop - 1 : 0)
} else init(595)
if (query.has('event')) flow.selectEvent(query.get('event')!)
if (query.get('view') === 'history') {
  tab = 2
  inspect()
  $('inspector').scrollIntoView({ block: 'start' })
}
