const shapes: Record<string, string> = {
  help: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M9 9a3 3 0 1 1 4 3c-1 .4-1 1-1 2m0 3h.01',
  settings:
    'M3 6h4m4 0h10M3 18h4m4 0h10M3 12h10m4 0h4M7 6a2 2 0 1 0 4 0 2 2 0 1 0-4 0M7 18a2 2 0 1 0 4 0 2 2 0 1 0-4 0M13 12a2 2 0 1 0 4 0 2 2 0 1 0-4 0',
  reset: 'M3 4v6h6M4 10a8.5 8.5 0 1 1 .4 6',
  wave: 'M2 12h4l3-9 5 18 3-12 2 3h3',
  down: 'M6 9l6 6 6-6',
  edit: 'M12 20h9M4 16 16 4a2.8 2.8 0 0 1 4 4L8 20l-5 1zM14 6l4 4',
  next: 'M5 5v14l11-7zM19 5v14',
  back: 'M19 5v14L8 12zM5 5v14',
  end: 'M2 6v12l8-6zM11 6v12l8-6zM22 5v14',
  play: 'M6 4v16l14-8z',
  pause: 'M6 4h4v16H6zM14 4h4v16h-4z',
  flag: 'M5 21V4c5-5 9 5 15 0v10c-6 5-10-5-15 0',
  cube: 'M2.5 7 12 2l9.5 5v10L12 22l-9.5-5zM2.5 7l9.5 5 9.5-5M12 12v10',
  grid: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  expand: 'M3 9V3h6M15 3h6v6M21 15v6h-6M9 21H3v-6',
  focus: 'M3 9V5h4M17 5h4v4M21 15v4h-4M7 19H3v-4M8 12a4 4 0 1 1 8 0 4 4 0 1 1-8 0',
  book: 'M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14',
  close: 'M5 5l14 14M19 5 5 19',
  arrow: 'M3 12h18M15 6l6 6-6 6',
  bars: 'M4 20V10m5 10V4m5 16v-8m5 8V7',
  log: 'M8 5h13M8 12h13M8 19h13M3 5h.1M3 12h.1M3 19h.1',
}
export const icon = (name: string) =>
  `<svg class="svg" aria-hidden="true" viewBox="0 0 24 24" fill="${['pause', 'play'].includes(name) ? 'currentColor' : 'none'}" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"><path d="${shapes[name]}"/></svg>`
