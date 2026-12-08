import { describe, expect, it } from 'vitest';
import { altLabel, globalAction, gridAction, modLabel, type KeyLike } from './keys';

const key = (k: string, code: string, mods: Partial<KeyLike> = {}): KeyLike => ({
  key: k,
  code,
  ctrlKey: false,
  metaKey: false,
  shiftKey: false,
  altKey: false,
  ...mods,
});

describe('global shortcuts', () => {
  it('work by physical key, whatever the layout', () => {
    // Russian layout: the Z key types "я", S types "ы".
    expect(globalAction(key('я', 'KeyZ', { ctrlKey: true }), false)).toBe('undo');
    expect(globalAction(key('Я', 'KeyZ', { ctrlKey: true, shiftKey: true }), false)).toBe('redo');
    expect(globalAction(key('н', 'KeyY', { ctrlKey: true }), false)).toBe('redo');
    expect(globalAction(key('ы', 'KeyS', { metaKey: true }), false)).toBe('save');
  });

  it('leave undo to a text field while typing, but keep save and search', () => {
    expect(globalAction(key('z', 'KeyZ', { ctrlKey: true }), true)).toBeNull();
    expect(globalAction(key('s', 'KeyS', { ctrlKey: true }), true)).toBe('save');
    expect(globalAction(key('f', 'KeyF', { ctrlKey: true }), true)).toBe('search');
    expect(globalAction(key('/', 'Slash'), true)).toBeNull();
  });

  it('open search with / and help with ?', () => {
    expect(globalAction(key('/', 'Slash'), false)).toBe('search');
    expect(globalAction(key('?', 'Slash', { shiftKey: true }), false)).toBe('help');
    expect(globalAction(key(',', 'Slash', { shiftKey: true }), false)).toBe('help');
    expect(globalAction(key('z', 'KeyZ', { ctrlKey: true, altKey: true }), false)).toBeNull();
  });

  it('step the period with Alt+PageUp / Alt+PageDown and open its picker with Alt+P, on any layout', () => {
    expect(globalAction(key('PageUp', 'PageUp', { altKey: true }), false)).toBe('periodPrev');
    expect(globalAction(key('PageDown', 'PageDown', { altKey: true }), false)).toBe('periodNext');
    expect(globalAction(key('p', 'KeyP', { altKey: true }), false)).toBe('periodPick');
    // Russian layout; macOS, where ⌥P types "π".
    expect(globalAction(key('з', 'KeyP', { altKey: true }), false)).toBe('periodPick');
    expect(globalAction(key('π', 'KeyP', { altKey: true }), false)).toBe('periodPick');
  });

  it('leave the browser’s and the system’s Alt keys alone, and never fire while typing', () => {
    // Back and Forward.
    expect(globalAction(key('ArrowLeft', 'ArrowLeft', { altKey: true }), false)).toBeNull();
    expect(globalAction(key('ArrowRight', 'ArrowRight', { altKey: true }), false)).toBeNull();
    // Browser menus and the address bar.
    expect(globalAction(key('d', 'KeyD', { altKey: true }), false)).toBeNull();
    expect(globalAction(key('f', 'KeyF', { altKey: true }), false)).toBeNull();
    // AltGr (Ctrl+Alt on Windows) types characters; Shift and ⌘ make other shortcuts.
    expect(globalAction(key('§', 'KeyP', { altKey: true, ctrlKey: true }), false)).toBeNull();
    expect(globalAction(key('PageUp', 'PageUp', { altKey: true, shiftKey: true }), false)).toBeNull();
    expect(globalAction(key('PageUp', 'PageUp', { altKey: true, metaKey: true }), false)).toBeNull();
    // In a text field or a cell editor nothing happens.
    expect(globalAction(key('PageUp', 'PageUp', { altKey: true }), true)).toBeNull();
    expect(globalAction(key('p', 'KeyP', { altKey: true }), true)).toBeNull();
    // Without Alt the keys stay the grid's (a page up, typing "p").
    expect(globalAction(key('PageUp', 'PageUp'), false)).toBeNull();
    expect(globalAction(key('p', 'KeyP'), false)).toBeNull();
  });

  it('name the modifiers as the platform does', () => {
    expect([modLabel('Win32'), altLabel('Win32')]).toEqual(['Ctrl', 'Alt']);
    expect([modLabel('MacIntel'), altLabel('MacIntel')]).toEqual(['⌘', '⌥']);
  });
});

describe('grid keys', () => {
  it('move, extend and jump', () => {
    expect(gridAction(key('ArrowDown', 'ArrowDown'))).toEqual({ type: 'move', dRow: 1, dCol: 0, extend: false });
    expect(gridAction(key('ArrowUp', 'ArrowUp', { shiftKey: true }))).toEqual({ type: 'move', dRow: -1, dCol: 0, extend: true });
    expect(gridAction(key('ArrowRight', 'ArrowRight', { ctrlKey: true }))).toEqual({ type: 'move', dRow: 0, dCol: Infinity, extend: false });
    expect(gridAction(key('Home', 'Home', { ctrlKey: true }))).toEqual({ type: 'edge', edge: 'start', grid: true, extend: false });
    expect(gridAction(key('End', 'End'))).toEqual({ type: 'edge', edge: 'end', grid: false, extend: false });
    expect(gridAction(key('PageDown', 'PageDown'))).toEqual({ type: 'page', dir: 1, extend: false });
  });

  it('edit, select, delete, fill, copy', () => {
    expect(gridAction(key('Enter', 'Enter'))).toEqual({ type: 'edit' });
    expect(gridAction(key('F2', 'F2'))).toEqual({ type: 'edit' });
    expect(gridAction(key('5', 'Digit5'))).toEqual({ type: 'type', char: '5' });
    expect(gridAction(key('ш', 'KeyI'))).toEqual({ type: 'type', char: 'ш' });
    expect(gridAction(key(' ', 'Space'))).toEqual({ type: 'toggleSelect' });
    expect(gridAction(key('ф', 'KeyA', { ctrlKey: true }))).toEqual({ type: 'selectAll' });
    expect(gridAction(key('в', 'KeyD', { ctrlKey: true }))).toEqual({ type: 'fillDown' });
    expect(gridAction(key('с', 'KeyC', { ctrlKey: true }))).toEqual({ type: 'copy' });
    expect(gridAction(key('Delete', 'Delete'))).toEqual({ type: 'delete' });
    expect(gridAction(key('Tab', 'Tab', { shiftKey: true }))).toEqual({ type: 'tab', dir: -1 });
    expect(gridAction(key('Escape', 'Escape'))).toEqual({ type: 'escape' });
    expect(gridAction(key('v', 'KeyV', { ctrlKey: true }))).toBeNull();
    expect(gridAction(key('Shift', 'ShiftLeft', { shiftKey: true }))).toBeNull();
    // Alt+PageUp/PageDown belong to the period, not to the grid's paging.
    expect(gridAction(key('PageUp', 'PageUp', { altKey: true }))).toBeNull();
  });

  it('add a row with Insert or Ctrl+Enter (Ctrl+V is the paste event, not a key)', () => {
    expect(gridAction(key('Insert', 'Insert'))).toEqual({ type: 'newRow' });
    expect(gridAction(key('Enter', 'Enter', { ctrlKey: true }))).toEqual({ type: 'newRow' });
    expect(gridAction(key('Enter', 'Enter', { metaKey: true }))).toEqual({ type: 'newRow' });
    expect(gridAction(key('Insert', 'Insert', { shiftKey: true }))).toBeNull();
    expect(gridAction(key('Insert', 'Insert', { ctrlKey: true }))).toBeNull();
  });
});
