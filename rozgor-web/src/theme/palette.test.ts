import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { beforeAll, describe, expect, it } from 'vitest';
import { compile } from 'tailwindcss';

/**
 * The palettes as the browser gets them. index.css keeps the dark palette once and a variant writes it
 * into two rules (a dark device without an explicit "light" choice; an explicit "dark" choice), so the
 * check is on Tailwind's output, not on the source text. index.html paints the page before that CSS
 * arrives (splash, browser chrome): its colours must be the palettes' page colours.
 */
const read = (...path: string[]) => readFileSync(join(process.cwd(), ...path), 'utf8');

const BROWSER = ":root:not([data-shell='telegram'])";
const DARK_DEVICE = `${BROWSER}:not([data-theme='light'])`;
const EXPLICIT_DARK = `${BROWSER}[data-theme='dark']`;
const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

/** `name: value;` pairs of a block body (custom properties, `color-scheme`), whitespace normalised. */
function declarations(body: string): Record<string, string> {
  return Object.fromEntries(
    body
      .split(';')
      .map((d) => d.trim())
      .filter(Boolean)
      .map((d) => [d.slice(0, d.indexOf(':')).trim(), d.slice(d.indexOf(':') + 1).replace(/\s+/g, ' ').trim()]),
  );
}

/** The declarations of the one rule with exactly `selector` (directly inside `media`, if given). */
function rule(css: string, selector: string, media?: string): Record<string, string> {
  const block = `(?:^|[\\s}])${escape(selector)}\\s*\\{([^{}]*)\\}`;
  const found = [...css.matchAll(new RegExp(media ? `${escape(media)}\\s*\\{\\s*${block}\\s*\\}` : block, 'g'))];
  expect(found, `${media ?? ''} ${selector}`).toHaveLength(1);
  return declarations(found[0]![1]!);
}

let css = '';
let light: Record<string, string> = {};
let dark: Record<string, string> = {};

beforeAll(async () => {
  // Tailwind's own stylesheet is left out: only the app's rules matter here.
  const source = read('src', 'index.css').replace(/^@import 'tailwindcss';$/m, '');
  css = (await compile(source, { base: process.cwd() })).build([]);
  light = rule(css, ':root');
  dark = rule(css, DARK_DEVICE, '@media (prefers-color-scheme: dark)');
});

describe('index.css palettes', () => {
  it('light is the base, on :root', () => {
    expect(light['color-scheme']).toBe('light');
    expect(light['--page']).toMatch(/^#[0-9a-f]{6}$/);
  });

  it('dark applies on a dark device without an explicit light choice and on an explicit dark choice: the same block', () => {
    expect(dark['color-scheme']).toBe('dark');
    expect(rule(css, EXPLICIT_DARK)).toEqual(dark);
  });

  it('dark sets every colour the light palette sets', () => {
    const colours = (p: Record<string, string>) => Object.keys(p).filter((k) => !k.startsWith('--inset-')).sort();
    expect(colours(dark)).toEqual(colours(light));
  });

  it('only those two rules switch to dark, and both leave the Telegram shell alone', () => {
    expect(css.match(/[\s{;]color-scheme:\s*dark\s*;/g)).toHaveLength(2); // the declaration, not the media feature
    // Selectors that read the theme itself (`data-theme-switching` only turns transitions off).
    const themed = [...css.matchAll(/([^{};]+)\{/g)].map((m) => m[1]!.trim()).filter((s) => /\[data-theme[=\]]/.test(s));
    expect(themed).toEqual([DARK_DEVICE, EXPLICIT_DARK]);
  });
});

describe('index.html paints with the same colours before the CSS arrives', () => {
  const html = read('index.html');
  const style = /<style>([\s\S]*?)<\/style>/.exec(html)![1]!;
  const background = (selector: string, media?: string) => {
    const value = rule(style, selector, media).background!;
    return /(#[0-9a-f]{6})\)*$/.exec(value)![1];
  };

  it('the splash background: light, dark on a dark device unless light is chosen, dark when chosen', () => {
    expect(background('html')).toBe(light['--page']);
    expect(background("html:not([data-theme='light'])", '@media (prefers-color-scheme: dark)')).toBe(dark['--page']);
    expect(background("html[data-theme='dark']")).toBe(dark['--page']);
  });

  it('the browser chrome (theme-color): each scheme’s page colour', () => {
    const meta = (scheme: string) => new RegExp(`<meta name="theme-color" content="([^"]+)" media="\\(prefers-color-scheme: ${scheme}\\)"`).exec(html)?.[1];
    expect([meta('light'), meta('dark')]).toEqual([light['--page'], dark['--page']]);
  });
});
