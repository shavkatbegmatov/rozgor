#!/usr/bin/env node
// Bundle budget (CLAUDE.md): the initial JS — entry chunk plus everything it imports statically —
// must stay within 150 KB gzip. Lazy chunks (dynamic import) are reported but not counted.
//
// The entry is read from dist/index.html (<script type="module" src>); static imports are followed
// recursively through `import ... from "./x.js"` / `import "./x.js"` in the emitted chunks.
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { join, dirname, posix } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

const LIMIT_BYTES = 150 * 1024;
const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const dist = join(root, 'dist');

if (!existsSync(join(dist, 'index.html'))) {
  console.error('check-bundle: dist/index.html not found; run vite build first');
  process.exit(1);
}

const html = readFileSync(join(dist, 'index.html'), 'utf8');
const entryMatch = /<script[^>]*type="module"[^>]*src="\/?([^"]+)"/.exec(html);
if (!entryMatch) {
  console.error('check-bundle: no module entry script in dist/index.html');
  process.exit(1);
}

const gz = (path) => gzipSync(readFileSync(join(dist, path)), { level: 9 }).length;
const kb = (n) => `${(n / 1024).toFixed(1)} KB`;

// Static import specifiers in minified ESM: `import{a}from"./x.js"`, `import"./x.js"`, `export{a}from"./x.js"`.
const STATIC_IMPORT = /(?:^|[;\s}])(?:import|export)\s*(?:[\w*{}\s,$]*?from\s*)?["'](\.{1,2}\/[^"']+\.js)["']/g;

const initial = new Set();
const queue = [entryMatch[1]];
while (queue.length) {
  const file = queue.pop();
  if (initial.has(file)) continue;
  initial.add(file);
  const source = readFileSync(join(dist, file), 'utf8');
  for (const m of source.matchAll(STATIC_IMPORT)) {
    queue.push(posix.normalize(posix.join(posix.dirname(file), m[1])));
  }
}
// Vite also emits <link rel="modulepreload"> for static deps; include them for safety.
for (const m of html.matchAll(/<link[^>]*rel="modulepreload"[^>]*href="\/?([^"]+)"/g)) initial.add(m[1]);

const assets = readdirSync(join(dist, 'assets'));
const allJs = assets.filter((f) => f.endsWith('.js')).map((f) => `assets/${f}`);
const lazy = allJs.filter((f) => !initial.has(f));
const css = assets.filter((f) => f.endsWith('.css')).map((f) => `assets/${f}`);

let total = 0;
console.log('\nInitial JS (gzip):');
for (const file of initial) {
  const size = gz(file);
  total += size;
  console.log(`  ${file.padEnd(40)} ${kb(size)}`);
}
console.log(`  ${'total'.padEnd(40)} ${kb(total)}  (budget ${kb(LIMIT_BYTES)})`);
if (lazy.length) {
  console.log('Lazy JS (gzip, not counted):');
  for (const file of lazy) console.log(`  ${file.padEnd(40)} ${kb(gz(file))}`);
}
for (const file of css) console.log(`CSS ${file} ${kb(gz(file))} gzip`);

if (total > LIMIT_BYTES) {
  console.error(`\ncheck-bundle: initial JS ${kb(total)} exceeds the ${kb(LIMIT_BYTES)} budget`);
  process.exit(1);
}
console.log('check-bundle: OK\n');
