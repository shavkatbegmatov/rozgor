import { describe, expect, it } from 'vitest';
import { globalAction, gridAction, type KeyLike } from './keys';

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
  });

  it('add a row with Insert or Ctrl+Enter (Ctrl+V is the paste event, not a key)', () => {
    expect(gridAction(key('Insert', 'Insert'))).toEqual({ type: 'newRow' });
    expect(gridAction(key('Enter', 'Enter', { ctrlKey: true }))).toEqual({ type: 'newRow' });
    expect(gridAction(key('Enter', 'Enter', { metaKey: true }))).toEqual({ type: 'newRow' });
    expect(gridAction(key('Insert', 'Insert', { shiftKey: true }))).toBeNull();
    expect(gridAction(key('Insert', 'Insert', { ctrlKey: true }))).toBeNull();
  });
});
