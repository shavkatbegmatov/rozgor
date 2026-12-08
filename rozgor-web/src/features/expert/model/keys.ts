/**
 * The keyboard map. Letters are matched by `event.code` (the physical key), so shortcuts work the
 * same with a Russian or Cyrillic Uzbek layout. Shortcuts never fire while the user types in a field,
 * except save (Ctrl+S) and search (Ctrl+F), which the browser would otherwise take.
 *
 * The period has the only Alt (⌥) shortcuts: Alt+PageUp / Alt+PageDown step it (as in Outlook's
 * calendar; the grid's PageUp/PageDown take no modifier) and Alt+P opens the picker. Alt+← / Alt+→
 * stay the browser's Back and Forward, Ctrl/⌘+PageUp/PageDown its tabs, ⌘+[ / ⌘+] its history on
 * macOS; no browser binds Alt+P or Alt+PageUp/PageDown. AltGr (Ctrl+Alt on Windows) types characters
 * and is left alone.
 */
export interface KeyLike {
  key: string;
  code: string;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
}

export type GlobalAction = 'undo' | 'redo' | 'save' | 'search' | 'help' | 'periodPrev' | 'periodNext' | 'periodPick';

export type GridAction =
  /** Arrows; `Infinity` for Ctrl+Arrow (to the edge). */
  | { type: 'move'; dRow: number; dCol: number; extend: boolean }
  | { type: 'page'; dir: 1 | -1; extend: boolean }
  /** Home/End: first or last column of the row; with Ctrl: first or last cell of the grid. */
  | { type: 'edge'; edge: 'start' | 'end'; grid: boolean; extend: boolean }
  | { type: 'tab'; dir: 1 | -1 }
  | { type: 'edit' }
  | { type: 'type'; char: string }
  | { type: 'toggleSelect' }
  | { type: 'selectAll' }
  | { type: 'delete' }
  | { type: 'fillDown' }
  | { type: 'copy' }
  /** Insert or Ctrl+Enter: a new row (paste comes as the grid's paste event, not a key). */
  | { type: 'newRow' }
  | { type: 'escape' };

const mod = (e: KeyLike) => e.ctrlKey || e.metaKey;

/** Shortcuts of the whole screen (`typing`: focus is in a text field or an open editor). */
export function globalAction(e: KeyLike, typing: boolean): GlobalAction | null {
  if (e.altKey) return typing || mod(e) || e.shiftKey ? null : periodAction(e);
  if (mod(e)) {
    if (e.code === 'KeyS') return 'save';
    if (e.code === 'KeyF') return 'search';
    if (typing) return null;
    if (e.code === 'KeyZ') return e.shiftKey ? 'redo' : 'undo';
    if (e.code === 'KeyY') return 'redo';
    return null;
  }
  if (typing) return null;
  if (e.key === '?' || (e.code === 'Slash' && e.shiftKey)) return 'help';
  if (e.code === 'Slash' || e.key === '/') return 'search';
  return null;
}

function periodAction(e: KeyLike): GlobalAction | null {
  if (e.key === 'PageUp') return 'periodPrev';
  if (e.key === 'PageDown') return 'periodNext';
  return e.code === 'KeyP' ? 'periodPick' : null;
}

const ARROWS: Record<string, [number, number]> = {
  ArrowUp: [-1, 0],
  ArrowDown: [1, 0],
  ArrowLeft: [0, -1],
  ArrowRight: [0, 1],
};

/** Keys of the grid while it has focus and no cell is being edited. */
export function gridAction(e: KeyLike): GridAction | null {
  if (e.altKey) return null;
  const arrow = ARROWS[e.key];
  if (arrow) {
    // 0 × Infinity would be NaN: only the moving axis jumps.
    const far = (d: number) => (d === 0 || !mod(e) ? d : d * Infinity);
    return { type: 'move', dRow: far(arrow[0]), dCol: far(arrow[1]), extend: e.shiftKey };
  }
  switch (e.key) {
    case 'PageUp':
    case 'PageDown':
      return { type: 'page', dir: e.key === 'PageUp' ? -1 : 1, extend: e.shiftKey };
    case 'Home':
    case 'End':
      return { type: 'edge', edge: e.key === 'Home' ? 'start' : 'end', grid: mod(e), extend: e.shiftKey };
    case 'Tab':
      return mod(e) ? null : { type: 'tab', dir: e.shiftKey ? -1 : 1 };
    case 'Enter':
      return mod(e) ? { type: 'newRow' } : { type: 'edit' };
    case 'F2':
      return mod(e) ? null : { type: 'edit' };
    case 'Insert':
      return mod(e) || e.shiftKey ? null : { type: 'newRow' };
    case 'Delete':
      return mod(e) ? null : { type: 'delete' };
    case 'Escape':
      return { type: 'escape' };
  }
  if (mod(e)) {
    if (e.code === 'KeyA') return { type: 'selectAll' };
    if (e.code === 'KeyD') return { type: 'fillDown' };
    if (e.code === 'KeyC') return { type: 'copy' };
    return null;
  }
  if (e.code === 'Space' || e.key === ' ') return { type: 'toggleSelect' };
  if (e.key.length === 1) return { type: 'type', char: e.key };
  return null;
}

const isApple = (platform: string) => /Mac|iPhone|iPad/.test(platform);

/** "Ctrl" or "⌘" for shortcut hints. */
export function modLabel(platform: string): string {
  return isApple(platform) ? '⌘' : 'Ctrl';
}

/** "Alt" or "⌥" for shortcut hints. */
export function altLabel(platform: string): string {
  return isApple(platform) ? '⌥' : 'Alt';
}
