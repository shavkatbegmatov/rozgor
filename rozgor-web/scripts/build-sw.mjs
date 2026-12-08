#!/usr/bin/env node
// Writes dist/sw.js: the hand-written service worker (no libraries), after `vite build`.
//
//   - the logic is src/sw/logic.ts (unit-tested), transpiled here with the TypeScript compiler
//     already in devDependencies, its `export`s removed, wrapped in an IIFE with the event wiring
//   - precache: core = the shell ("/"), index.html's classic boot scripts (public/theme-boot.js), the
//     entry chunk with its static imports and the CSS (must all install); optional = the offline
//     entry screens, the icons and the manifest (best effort). Every other hashed file is cached the
//     first time it is fetched; unchanged files are reused from the previous version's cache, both
//     when installing and when activating
//   - the version hashes the content of every precached file (index.html, manifest, icons) and the
//     list of built assets, so a new build is a new worker; the Go server serves sw.js `no-cache`
import { createHash } from 'node:crypto';
import { existsSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { join, posix, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

const root = fileURLToPath(new URL('..', import.meta.url));
const dist = join(root, 'dist');
if (!existsSync(join(dist, 'index.html'))) {
  console.error('build-sw: dist/index.html not found; run vite build first');
  process.exit(1);
}

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(full);
    else yield full;
  }
}

const html = readFileSync(join(dist, 'index.html'), 'utf8');
const allAssets = [...walk(join(dist, 'assets'))]
  .filter((f) => /\.(js|css|svg|png|woff2)$/.test(f))
  .map((f) => '/' + relative(dist, f).replaceAll('\\', '/'))
  .sort();

/**
 * Every icon the app names — the manifest's icons and shortcut icons, and the <link rel="icon"> /
 * <link rel="apple-touch-icon"> of index.html — so the precache follows those files. Each must exist,
 * and a PNG must really be a PNG of the size it is declared with (a stale or misnamed export fails
 * the build instead of showing a blurry or cropped icon on someone's home screen).
 */
function iconFiles() {
  const manifest = JSON.parse(readFileSync(join(dist, 'manifest.webmanifest'), 'utf8'));
  const declared = [...(manifest.icons ?? []), ...(manifest.shortcuts ?? []).flatMap((s) => s.icons ?? [])];
  for (const m of html.matchAll(/<link\b[^>]*>/g)) {
    const tag = m[0];
    if (!/\brel="(?:icon|apple-touch-icon)"/.test(tag)) continue;
    const href = /\bhref="([^"]+)"/.exec(tag)?.[1];
    if (href) declared.push({ src: href, sizes: /\bsizes="([^"]+)"/.exec(tag)?.[1] ?? 'any' });
  }
  const files = new Set();
  for (const icon of declared) {
    const file = join(dist, icon.src.replace(/^\//, ''));
    if (!icon.src.startsWith('/') || !existsSync(file)) fail(`icon ${icon.src} is named but not built`);
    if (icon.src.endsWith('.png')) {
      const png = readFileSync(file);
      // The signature, then the IHDR chunk: width and height as big-endian 32-bit integers.
      if (png.length < 24 || png.toString('latin1', 1, 4) !== 'PNG' || png.toString('latin1', 12, 16) !== 'IHDR') fail(`icon ${icon.src} is not a PNG`);
      const size = `${png.readUInt32BE(16)}x${png.readUInt32BE(20)}`;
      if (icon.sizes !== size) fail(`icon ${icon.src} is ${size}, declared ${icon.sizes}`);
    }
    files.add(icon.src);
  }
  return [...files];
}

/**
 * The classic scripts index.html runs before the app (<script src> without type="module": the theme
 * boot, public/theme-boot.js). The shell runs them on every start, offline too, so they are core. Each
 * must be the app's own file and exist in the build.
 */
function bootScripts() {
  const files = [];
  for (const m of html.matchAll(/<script\b[^>]*>/g)) {
    const tag = m[0];
    const src = /\bsrc="([^"]+)"/.exec(tag)?.[1];
    if (!src || /\btype="module"/.test(tag)) continue;
    if (!/^\/(?!\/)/.test(src) || !existsSync(join(dist, src.slice(1)))) fail(`script ${src} is named but not built`);
    files.push(src);
  }
  return files;
}

function fail(message) {
  console.error(`build-sw: ${message}`);
  process.exit(1);
}

// Static imports in emitted chunks (as in check-bundle.mjs): what a chunk needs before it runs.
const STATIC_IMPORT = /(?:^|[;\s}])(?:import|export)\s*(?:[\w*{}\s,$]*?from\s*)?["'](\.{1,2}\/[^"']+\.js)["']/g;
function withStaticDeps(start) {
  const seen = new Set();
  const queue = [...start];
  while (queue.length) {
    const file = queue.pop();
    if (seen.has(file)) continue;
    seen.add(file);
    const source = readFileSync(join(dist, file.slice(1)), 'utf8');
    for (const m of source.matchAll(STATIC_IMPORT)) queue.push(posix.normalize(posix.join(posix.dirname(file), m[1])));
  }
  return seen;
}

// Core: the shell and everything the first paint needs (the boot scripts, the entry, its static
// imports, the CSS). All of it must install, or the previous version stays.
const entry = [...html.matchAll(/<script[^>]*type="module"[^>]*src="([^"]+)"/g), ...html.matchAll(/<link[^>]*rel="modulepreload"[^>]*href="([^"]+)"/g)].map((m) => m[1]);
const css = [...html.matchAll(/<link[^>]*rel="stylesheet"[^>]*href="([^"]+)"/g)].map((m) => m[1]);
const core = ['/', ...new Set([...bootScripts(), ...withStaticDeps(entry), ...css])].sort();
// Optional: what offline entry needs (the offline screens and their static imports), the icons and
// the manifest. Best effort; every other hashed file is cached the first time it is fetched.
const offlineChunks = allAssets.filter((p) => /^\/assets\/OfflineScreens-[^/]+\.js$/.test(p));
const rootFiles = ['/manifest.webmanifest', ...iconFiles()].filter((p) => existsSync(join(dist, p.slice(1))));
const optional = [...new Set([...withStaticDeps(offlineChunks), ...rootFiles])].filter((p) => !core.includes(p)).sort();

// The version covers the content of every precached file, the manifest and the icons included.
const hash = createHash('sha256');
for (const p of [...core, ...optional]) {
  hash.update(p);
  hash.update(readFileSync(join(dist, p === '/' ? 'index.html' : p.slice(1))));
}
hash.update(allAssets.join(','));
const version = hash.digest('hex').slice(0, 12);

const source = readFileSync(join(root, 'src/sw/logic.ts'), 'utf8');
const { outputText } = ts.transpileModule(source, {
  compilerOptions: { target: ts.ScriptTarget.ES2020, module: ts.ModuleKind.ESNext, removeComments: true },
});
const logic = outputText.replace(/^export\s+/gm, '').replace(/^\s*export\s*\{\s*\};?\s*$/gm, '').trim();
if (/\bimport\b|\bexport\b/.test(logic.replace(/'[^']*'|"[^"]*"|`[^`]*`/g, ''))) {
  console.error('build-sw: src/sw/logic.ts must stay self-contained (no import / export left)');
  process.exit(1);
}

const sw = `/* Roʻzgʻor service worker ${version}. Generated by scripts/build-sw.mjs from src/sw/logic.ts; do not edit. */
'use strict';
(() => {
const VERSION = ${JSON.stringify(version)};
const CORE = ${JSON.stringify(core)};
const OPTIONAL = ${JSON.stringify(optional)};
const BUILD_ASSETS = ${JSON.stringify(allAssets)};
${logic}
const CACHE = cacheName(VERSION);
const PRECACHED = new Set([...CORE, ...OPTIONAL]);
const share = createShareBox();

self.addEventListener('install', (event) => {
  // No skipWaiting here: a new version waits until the user taps "Yangilash".
  event.waitUntil(precache(caches, (url) => fetch(url, { cache: 'reload', credentials: 'same-origin' }), CACHE, CORE, OPTIONAL));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(cleanup(caches, CACHE, BUILD_ASSETS).then(() => self.clients.claim()));
});

self.addEventListener('fetch', (event) => {
  const request = event.request;
  const strategy = strategyFor(request, self.location.origin, PRECACHED);
  if (strategy === 'share') {
    // The only non-GET request handled here: the share target (see src/sw/logic.ts).
    event.respondWith(readShare(request).then((text) => {
      share.put(text);
      return Response.redirect(new URL(SHARE_REDIRECT, self.location.origin).toString(), 303);
    }));
  } else if (strategy === 'shell') event.respondWith(respondShell(request, caches, CACHE, fetch));
  else if (strategy === 'asset') event.respondWith(respondAsset(request, caches, CACHE, fetch));
});

self.addEventListener('message', (event) => {
  const data = event.data;
  if (data && data.type === 'SKIP_WAITING') self.skipWaiting();
  else if (data && data.type === 'TAKE_SHARE' && event.ports && event.ports[0]) event.ports[0].postMessage({ text: share.take() });
});
})();
`;

writeFileSync(join(dist, 'sw.js'), sw);
const size = statSync(join(dist, 'sw.js')).size;
console.log(`build-sw: dist/sw.js ${(size / 1024).toFixed(1)} KB, version ${version}, precache ${core.length} core + ${optional.length} optional files (of ${allAssets.length} built assets)`);
