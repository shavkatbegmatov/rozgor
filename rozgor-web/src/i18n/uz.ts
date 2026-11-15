/**
 * Uzbek (Latin) — the whole source dictionary: every key the app uses, the type of MessageKey, and
 * what tests compare against. At run time it is never imported as a whole: uz.core.ts ships in the
 * initial bundle; uz.more.ts arrives with the lazily loaded screens, and the phase 6 areas
 * (uz.kids.ts, uz.smart.ts, uz.offline.ts) with their own chunks (see i18n/index.ts, more.ts).
 */
import { uzCore } from './uz.core';
import { uzMore } from './uz.more';
import { uzKids } from './uz.kids';
import { uzOffline } from './uz.offline';
import { uzSmart } from './uz.smart';

export const uz = { ...uzCore, ...uzMore, ...uzKids, ...uzSmart, ...uzOffline } as const;
