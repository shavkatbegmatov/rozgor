// Writes .br and .gz copies next to every compressible file in dist.
//
// The Go server (rozgor-api/internal/webui) serves these as-is when the client
// accepts the encoding, so nothing is compressed at request time: the VPS spends
// no CPU on it and the phone still downloads ~100 KB instead of ~350 KB.
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { extname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { brotliCompressSync, constants, gzipSync } from 'node:zlib'

const root = fileURLToPath(new URL('../dist/', import.meta.url))
const COMPRESSIBLE = new Set(['.js', '.css', '.html', '.svg', '.json', '.webmanifest', '.txt'])
// Below this the encoding headers cost about as much as they save.
const MIN_BYTES = 1024

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name)
    if (entry.isDirectory()) yield* walk(full)
    else yield full
  }
}

let files = 0
let raw = 0
let br = 0

for (const file of walk(root)) {
  if (!COMPRESSIBLE.has(extname(file))) continue
  const size = statSync(file).size
  if (size < MIN_BYTES) continue

  const data = readFileSync(file)
  const brotli = brotliCompressSync(data, {
    params: {
      [constants.BROTLI_PARAM_QUALITY]: constants.BROTLI_MAX_QUALITY,
      [constants.BROTLI_PARAM_SIZE_HINT]: data.length,
    },
  })
  const gzip = gzipSync(data, { level: 9 })
  writeFileSync(`${file}.br`, brotli)
  writeFileSync(`${file}.gz`, gzip)

  files += 1
  raw += size
  br += brotli.length
  const kb = (n) => `${(n / 1024).toFixed(1)} KB`
  console.log(
    `  ${relative(root, file).replaceAll('\\', '/').padEnd(36)} ${kb(size).padStart(9)} → br ${kb(brotli.length).padStart(8)}, gz ${kb(gzip.length).padStart(8)}`,
  )
}

console.log(`precompress: ${files} files, ${(raw / 1024).toFixed(1)} KB → ${(br / 1024).toFixed(1)} KB (brotli)`)
