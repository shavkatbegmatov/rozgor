/**
 * Uzbek Latin → Cyrillic: how the uz-Cyrl texts are made from the uz ones (none is stored). Loaded
 * lazily, only when uz-Cyrl is the language (i18n/index.ts loadLocale).
 *
 * The same algorithm as rozgor-api/internal/i18n/translit.go; both test suites check the vectors and
 * the exception map of rozgor-api/internal/i18n/translit.json, so the two cannot drift. Rules: oʻ→ў,
 * gʻ→ғ, sh→ш, ch→ч, yo→ё, yu→ю, ya→я, ye→е, e→э at the start of a word (е elsewhere), ʼ→ъ, q→қ, h→ҳ,
 * x→х, the rest letter by letter; a digraph takes the case of its first letter (Sh, SH → Ш). Never
 * changed: placeholders ({name}, {name|dat}), format verbs (%s), HTML tags and entities, URLs and
 * domains, /commands, @usernames, code-like tokens (with _), words with letters Uzbek Latin does not
 * use (c without h, w), and anything that is not a Latin letter. Loanwords only through EXCEPTIONS:
 * "ts" stays "тс" unless a listed stem says "ц" (litsenziya → лицензия); a soft sign only in a listed
 * word's own form (sentabr → сентябрь), never before a suffix (parolni → паролни).
 */

/** Must equal translit.json's "exceptions" (checked by translit.test.ts). New ones go to both. */
export const EXCEPTIONS: Record<string, string> = {
  yanvar: 'январь',
  fevral: 'февраль',
  aprel: 'апрель',
  iyun: 'июнь',
  iyul: 'июль',
  sentabr: 'сентябрь',
  sentyabr: 'сентябрь',
  oktabr: 'октябрь',
  oktyabr: 'октябрь',
  noyabr: 'ноябрь',
  dekabr: 'декабрь',
  yan: 'янв',
  iyn: 'июн',
  iyl: 'июл',
  noy: 'ноя',
  profil: 'профиль',
  parol: 'пароль',
  nol: 'ноль',
  rol: 'роль',
  'filtr*': 'фильтр',
  'obyekt*': 'объект',
  'kvitansiya*': 'квитанция',
  'telegramʼ*': 'телеграм',
  forward: 'форвард',
  'litsenziya*': 'лицензия',
  avtomobil: 'автомобиль',
  google: 'google',
  sheets: 'sheets',
  QR: 'QR',
  SMS: 'SMS',
  ID: 'ID',
  IP: 'IP',
  MB: 'MB',
  KB: 'KB',
  PWA: 'PWA',
  CSV: 'CSV',
  JSON: 'JSON',
  PDF: 'PDF',
  HTML: 'HTML',
  ASCII: 'ASCII',
  API: 'API',
  URL: 'URL',
  USD: 'USD',
  UZS: 'UZS',
  EUR: 'EUR',
  RUB: 'RUB',
};

const OKINA = 'ʻ'; // U+02BB, in oʻ and gʻ
const TUTUQ = 'ʼ'; // U+02BC

const words = new Map<string, string>();
const exact = new Map<string, string>();
const stems: [string, string][] = [];
for (const [k, v] of Object.entries(EXCEPTIONS)) {
  if (k.endsWith('*')) stems.push([k.slice(0, -1), v]);
  else if (k !== k.toLowerCase()) exact.set(k, v);
  else words.set(k, v);
}
stems.sort((a, b) => b[0].length - a[0].length);

const SINGLE: Record<string, string> = {
  a: 'а', b: 'б', d: 'д', e: 'е', f: 'ф', g: 'г', h: 'ҳ', i: 'и', j: 'ж', k: 'к', l: 'л', m: 'м', n: 'н',
  o: 'о', p: 'п', q: 'қ', r: 'р', s: 'с', t: 'т', u: 'у', v: 'в', x: 'х', y: 'й', z: 'з',
};
const Y_VOWEL: Record<string, string> = { a: 'я', o: 'ё', u: 'ю', e: 'е' };

const isLetter = (c = '') => /^[A-Za-z]$/.test(c);
const isAlnum = (c = '') => /^[A-Za-z0-9]$/.test(c);
const isUpper = (c = '') => /^[A-Z]$/.test(c);
const isDigit = (c = '') => /^[0-9]$/.test(c);
const isWord = (c = '') => isAlnum(c) || c === '_' || c === OKINA || c === TUTUQ;
const lower = (c = '') => (isUpper(c) ? c.toLowerCase() : c);

/** Converts Uzbek Latin text to Uzbek Cyrillic. */
export function translit(s: string): string {
  const rs = Array.from(s);
  let out = '';
  for (let i = 0; i < rs.length; ) {
    const n = protectedAt(rs, i);
    if (n > 0) {
      out += rs.slice(i, i + n).join('');
      i += n;
    } else if (isWord(rs[i])) {
      const j = wordEnd(rs, i);
      out += word(rs.slice(i, j));
      i = j;
    } else {
      out += rs[i];
      i++;
    }
  }
  return out;
}

function startsAt(rs: string[], i: number, p: string): boolean {
  return Array.from(p).every((c, k) => rs[i + k] === c);
}

/** Length of a token at i that is copied unchanged (0: none). */
function protectedAt(rs: string[], i: number): number {
  const r = rs[i];
  const prev = rs[i - 1] ?? '';
  switch (r) {
    case '{': {
      const closing = rs[i + 1] === '{' ? '}}' : '}';
      for (let j = i + 1; j < rs.length; j++) {
        if (rs[j] === '\n') return 0;
        if (startsAt(rs, j, closing)) return j + closing.length - i;
      }
      return 0;
    }
    case '%': {
      let j = i + 1;
      if (rs[j] === '[') {
        let k = j + 1;
        while (isDigit(rs[k])) k++;
        if (k === j + 1 || rs[k] !== ']') return 0;
        j = k + 1;
      }
      while (rs[j] !== undefined && '-+#0'.includes(rs[j]!)) j++;
      while (isDigit(rs[j])) j++;
      if (rs[j] === '.') {
        j++;
        while (isDigit(rs[j])) j++;
      }
      return isLetter(rs[j]) || rs[j] === '%' ? j + 1 - i : 0;
    }
    case '<': {
      const next = rs[i + 1];
      if (next !== '/' && !isLetter(next)) return 0;
      for (let j = i + 1; j < rs.length && rs[j] !== '\n' && rs[j] !== '<'; j++) if (rs[j] === '>') return j + 1 - i;
      return 0;
    }
    case '&': {
      let j = i + 1;
      if (rs[j] === '#') j++;
      let k = j;
      while (isAlnum(rs[k])) k++;
      return k > j && rs[k] === ';' ? k + 1 - i : 0;
    }
    case '/':
    case '@': {
      // "/command" after a space or an opening mark; "@username" anywhere.
      const next = rs[i + 1];
      if (r === '/' ? isWord(prev) || prev === '/' || !isLetter(next) : !(isAlnum(next) || next === '_')) return 0;
      let j = i + 1;
      while (isAlnum(rs[j]) || rs[j] === '_') j++;
      return j - i;
    }
    case 'h':
    case 'w': {
      if (isWord(prev) || !(startsAt(rs, i, 'http://') || startsAt(rs, i, 'https://') || startsAt(rs, i, 'www.'))) return 0;
      let j = i;
      while (j < rs.length && rs[j] !== ' ' && rs[j] !== '\n' && rs[j] !== '\t') j++;
      return j - i;
    }
  }
  return 0;
}

/** End of the word at i: word characters, and dots between letters or digits (a domain, a file name). */
function wordEnd(rs: string[], i: number): number {
  let j = i;
  while (j < rs.length && (isWord(rs[j]) || (rs[j] === '.' && isAlnum(rs[j - 1]) && isAlnum(rs[j + 1])))) j++;
  return j;
}

/** A dot or underscore (domain, code), or a letter Uzbek Latin does not use (c not starting ch, w). */
function foreign(w: string[]): boolean {
  return w.some((r, k) => r === '.' || r === '_' || lower(r) === 'w' || (lower(r) === 'c' && lower(w[k + 1]) !== 'h'));
}

function allUpper(w: string[]): boolean {
  const letters = w.filter(isLetter);
  return letters.length > 1 && letters.every(isUpper);
}

/** The replacement in the case of src: UPPER, Title or as written. */
function withCase(src: string[], replacement: string): string {
  if (allUpper(src)) return replacement.toUpperCase();
  if (isUpper(src[0])) return replacement.charAt(0).toUpperCase() + replacement.slice(1);
  return replacement;
}

function word(w: string[]): string {
  const s = w.join('');
  const ex = exact.get(s);
  if (ex !== undefined) return ex;
  const low = s.toLowerCase();
  const v = words.get(low);
  if (v !== undefined) return v === low ? s : withCase(w, v);
  if (foreign(w)) return s;
  for (const [from, to] of stems) {
    if (low.startsWith(from)) {
      const n = Array.from(from).length;
      return withCase(w.slice(0, n), to) + letters(w.slice(n), false, allUpper(w));
    }
  }
  return letters(w, true, false);
}

/** Letter by letter; start: w begins the word (e → э); upper: capitals throughout (tail of an UPPER word). */
function letters(w: string[], start: boolean, upper: boolean): string {
  let out = '';
  for (let k = 0; k < w.length; ) {
    const r = w[k]!;
    const l = lower(r);
    const next = lower(w[k + 1]);
    const up = isUpper(r) || (upper && isLetter(r));
    const yv = l === 'y' ? Y_VOWEL[next] : undefined;
    let c: string;
    let n = 1;
    if ((l === 'o' || l === 'g') && w[k + 1] === OKINA) [c, n] = [l === 'o' ? 'ў' : 'ғ', 2];
    else if (l === 's' && next === 'h') [c, n] = ['ш', 2];
    else if (l === 'c' && next === 'h') [c, n] = ['ч', 2];
    else if (yv && !(next === 'o' && w[k + 2] === OKINA)) [c, n] = [yv, 2];
    else if (r === TUTUQ) c = 'ъ';
    else if (l === 'e' && k === 0 && start) c = 'э';
    else c = SINGLE[l] ?? r;
    out += up ? c.toUpperCase() : c;
    k += n;
  }
  return out;
}
