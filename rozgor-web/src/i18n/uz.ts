/**
 * Uzbek (Latin) — the whole source dictionary: every key the app uses, the type of MessageKey, and
 * what tests compare against. At run time it is never imported as a whole: uz.core.ts ships in the
 * initial bundle and uz.more.ts arrives with the lazily loaded screens (see i18n/index.ts, more.ts).
 */
import { uzCore } from './uz.core';
import { uzMore } from './uz.more';

export const uz = { ...uzCore, ...uzMore } as const;
