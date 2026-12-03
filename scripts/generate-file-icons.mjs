import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { resolve } from 'node:path'

const root = fileURLToPath(new URL('../', import.meta.url))
const output = resolve(root, 'frontend/src/assets/file-icons')
// The catalog remains the source of truth for IDs and format/name mappings.
const { icons } = JSON.parse(readFileSync(resolve(output, 'manifest.json'), 'utf8'))
const glyphs = JSON.parse(readFileSync(new URL('./file-icon-glyphs.json', import.meta.url), 'utf8'))
const escape = value => value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;')
const mix = (a, b, amount) => '#' + [1, 3, 5].map(i =>
  Math.round(parseInt(a.slice(i, i + 2), 16) * (1 - amount) + parseInt(b.slice(i, i + 2), 16) * amount)
    .toString(16).padStart(2, '0')).join('').toUpperCase()

// E「明快鲜彩」: dark upper-right center and light outer edge.
// Keys retain the catalog's existing semantic color groups.
const palettes = {
  '#718096': ['#7C8DA7', '#B3C1D5'],
  '#526782': ['#5F7FA4', '#A2BCD7'],
  '#3265BE': ['#347DD8', '#8ABCF0'],
  '#25815C': ['#269A76', '#83D2B4'],
  '#C05A31': ['#E28442', '#F4B98C'],
  '#BD4554': ['#DB5C73', '#F4A1B2'],
  '#8D4FB3': ['#9B64CB', '#C9A4EB'],
  '#B14579': ['#CE5C99', '#EBA0C6'],
  '#6C54AE': ['#7469D1', '#B2A8EE'],
  '#77599C': ['#936EC6', '#C4A7E4'],
  '#476E9F': ['#367CB2', '#8FBEE1'],
  '#AA7732': ['#C28B35', '#E8C382'],
  '#A34383': ['#BB5A9B', '#E09BC8'],
  '#B18B35': ['#D1A137', '#F1D383'],
  '#805E91': ['#A369C2', '#CDA7E5'],
  '#A37220': ['#C59B35', '#E9CB7F'],
  '#367CA0': ['#2F98B8', '#8DD0E2'],
  '#A96191': ['#CE75AC', '#ECAED3'],
  '#A1832F': ['#B59F33', '#DECD7E'],
  '#42728E': ['#408BB3', '#92C5E2'],
  '#4C775B': ['#4B9E7A', '#9FD2B9'],
  '#627183': ['#6B89A3', '#ACC3D7'],
  '#3C8590': ['#299FA6', '#8CD5D7'],
  '#4C6EAD': ['#4A83D2', '#97BDF0'],
  '#67778E': ['#7B8EA9', '#B4C3DA'],
  '#35867D': ['#25A58E', '#86D8C3'],
  '#437F9B': ['#368FAC', '#91C9DD'],
  '#96752A': ['#B0953F', '#DECA8A'],
  '#B76141': ['#D07D55', '#EBB298'],
}

const ids = new Set()
const assets = icons.map(icon => {
  const { id, label, color } = icon
  if (!/^[a-z0-9-]+$/.test(id) || id === 'folder' || ids.has(id)) throw new Error(`Invalid or duplicate icon ID: ${id}`)
  ids.add(id)
  if (!Object.hasOwn(glyphs, id)) throw new Error(`Missing filled symbol: ${id}`)
  if (!Object.hasOwn(palettes, color)) throw new Error(`Missing color palette: ${id} (${color})`)
  const [center, outer] = palettes[color]
  const paper = `xfile-paper-${id}`
  const fold = `xfile-fold-${id}`
  const radial = (name, stops) => `<radialGradient id="${name}" gradientUnits="userSpaceOnUse" cx="21" cy="2" fx="21" fy="2" r="27">${stops.map(([offset, value]) => `<stop offset="${offset}" stop-color="${value}"/>`).join('')}</radialGradient>`
  const glyph = glyphs[id].replaceAll('__PAPER__', `url(#${paper})`)
  return [id, `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" role="img" aria-label="${escape(label)}">
  <title>${escape(label)}</title>
  <defs>${radial(paper, [['0', center], ['.18', center], ['.48', mix(center, outer, .12)], ['.74', mix(center, outer, .44)], ['1', outer]])}${radial(fold, [['0', mix(center, '#FFFFFF', .28)], ['1', mix(outer, '#FFFFFF', .28)]])}</defs>
  <path d="M5.5 2H14l7 7v11.5a2 2 0 0 1-2 2h-14a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z" fill="url(#${paper})" fill-rule="evenodd"/>
  <path d="m14 2 7 7h-5a2 2 0 0 1-2-2Z" fill="url(#${fold})" fill-rule="evenodd"/>
${glyph}
</svg>
`]
})

mkdirSync(output, { recursive: true })
for (const [id, svg] of assets) writeFileSync(resolve(output, `${id}.svg`), svg)
// Preserve the original folder, including its silhouette and flat fill.
writeFileSync(resolve(output, 'folder.svg'), `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" role="img" aria-label="文件夹">
  <title>文件夹</title>
  <path d="M4 4h5l2 2h9a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Z" fill="#E8B85A"/>
</svg>
`)
console.log(`Generated ${assets.length} radial-gradient file icons and the original folder (${assets.length + 1} SVGs).`)
