import { build } from 'esbuild'
import { readFileSync, writeFileSync } from 'node:fs'
const read = (p) => readFileSync(p, 'utf8')
const font = (dir, file, name, weight) => `
/* ${read('node_modules/' + dir + '/LICENSE')} */
@font-face{font-family:${name};font-weight:${weight};src:url(data:font/woff2;base64,${readFileSync('node_modules/' + dir + '/files/' + file + '.woff2').toString('base64')}) format('woff2')}`
const fonts =
  ['latin', 'cyrillic']
    .map((set) =>
      font('@fontsource-variable/manrope', 'manrope-' + set + '-wght-normal', 'Manrope', '200 800'),
    )
    .join('') + font('@fontsource/ibm-plex-mono', 'ibm-plex-mono-latin-500-normal', 'Plex', 500)
const bundle = await build({
  entryPoints: ['app.ts'],
  target: 'es2022',
  bundle: true,
  write: false,
  minify: true,
})
writeFileSync(
  '../docs/simulator.html',
  read('index.html')
    .replace('/*CSS*/', () => fonts.trimStart() + read('style.css'))
    .replace('/*JS*/', () => bundle.outputFiles[0].text.replaceAll('</script', '<\\/script')),
)
