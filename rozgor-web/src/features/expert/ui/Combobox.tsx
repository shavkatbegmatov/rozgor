/**
 * Pick one of many by typing: categories, accounts, members. Typing filters (case and apostrophe
 * spelling ignored), arrows move, Enter picks, Escape closes. The list floats over everything (a cell
 * editor's list is never clipped by the grid).
 *
 * `cell` variant: the list is open from the start and the caller ends editing (pick, cancel, Tab);
 * `field` variant: a form field that opens on typing, ArrowDown or a click.
 *
 * Typed text is never guessed into a value. It commits only when it names exactly one option
 * (`resolveTyped`): one option matches it, or one option's label is exactly it — or the user moved the
 * highlight to an option with the arrows (or clicked one). Enter on an untouched field keeps its value.
 * Otherwise:
 *   Enter / Tab   nothing is picked; the list stays open with a hint to pick one (`pickOne`);
 *   leaving       the typed text is dropped and the field shows its value as it was (a cell editor
 *                 closes without a change);
 *   Escape        the same as leaving.
 * So a field never shows one thing while holding another (a stale pick behind unmatched text).
 *
 * Items with a `group` are listed under its heading (a labelled `group` of the listbox) while the list
 * is untyped; typed text filters across groups and the headings go, as the indentation of child
 * categories does. A heading is never an option: the arrows, the highlight and Enter see items only.
 */
import { Fragment, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Check, ChevronDown } from 'lucide-react';
import { choiceRuns, filterChoices, resolveTyped, type ChoiceItem } from './choices';
import { Floating } from './Floating';
import { inputClass } from './primitives';
import { cx } from './cx';

export type { ChoiceItem };

export function Combobox({
  label,
  items,
  value,
  onPick,
  variant = 'field',
  seed,
  onCancel,
  onTab,
  placeholder,
  noMatches,
  pickOne,
  disabled,
  invalid,
  autoFocus,
  className,
}: {
  label: string;
  items: readonly ChoiceItem[];
  value: number | null;
  /** `blur`: picked because focus left with text that names exactly this option. */
  onPick: (value: number, via?: 'blur') => void;
  variant?: 'field' | 'cell';
  /** Cell variant: the first typed character that started editing. */
  seed?: string | null;
  onCancel?: () => void;
  /** Cell variant: Tab / Shift+Tab after picking (or without a change). */
  onTab?: (dir: 1 | -1) => void;
  placeholder?: string;
  noMatches: string;
  /** Shown when Enter or Tab meets text that matches several options. */
  pickOne: string;
  disabled?: boolean;
  invalid?: boolean;
  autoFocus?: boolean;
  className?: string;
}) {
  const listId = useId();
  const input = useRef<HTMLInputElement>(null);
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [query, setQuery] = useState(seed ?? '');
  const [typed, setTyped] = useState(!!seed);
  const [open, setOpen] = useState(variant === 'cell');
  // The user moved the highlight with the keys after the last keystroke: it is their choice. (A
  // pointer resting over the list only highlights; it never turns Enter into a guess.)
  const [navigated, setNavigated] = useState(false);
  const [ambiguous, setAmbiguous] = useState(false);
  const current = items.find((i) => i.value === value) ?? null;
  const shown = useMemo(() => (typed ? filterChoices(items, query) : [...items]), [items, query, typed]);
  const runs = useMemo(() => (typed ? [{ group: undefined, start: 0, items: shown }] : choiceRuns(shown)), [shown, typed]);
  const initialActive = Math.max(0, typed ? 0 : shown.findIndex((i) => i.value === value));
  const [active, setActive] = useState(initialActive);
  const activeIndex = Math.min(active, shown.length - 1);
  const activeItem = shown[activeIndex];

  /** What Enter or Tab would pick now (null: typed text that names no single option). */
  const chosen = (): ChoiceItem | null => {
    if (navigated) return activeItem ?? null;
    return typed ? resolveTyped(items, query) : null;
  };

  const reset = () => {
    setTyped(false);
    setQuery('');
    setNavigated(false);
    setAmbiguous(false);
  };

  const pick = (item: ChoiceItem, via?: 'blur') => {
    reset();
    if (variant === 'field') setOpen(false);
    onPick(item.value, via);
  };

  /** Enter or Tab on typed text that names no single option: nothing is picked, say why. */
  const refuse = () => {
    if (!query.trim()) {
      // Emptied text means nothing: back to the value as it was.
      reset();
      if (variant === 'cell') onCancel?.();
      return;
    }
    setOpen(true);
    setAmbiguous(shown.length > 0);
  };

  const move = (to: number) => {
    setActive(Math.max(0, Math.min(shown.length - 1, to)));
    setNavigated(true);
    setAmbiguous(false);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    switch (e.key) {
      case 'ArrowDown':
      case 'ArrowUp': {
        e.preventDefault();
        if (!open) {
          setOpen(true);
          return;
        }
        move(activeIndex + (e.key === 'ArrowDown' ? 1 : -1));
        return;
      }
      case 'PageDown':
      case 'PageUp':
        e.preventDefault();
        move(activeIndex + (e.key === 'PageDown' ? 8 : -8));
        return;
      case 'Enter': {
        e.preventDefault();
        e.stopPropagation();
        // Untouched (no typing, no arrows): Enter keeps the value as it is — the first option is
        // never taken just because it happens to be highlighted.
        const item = chosen();
        if (item) return pick(item);
        if (typed) return refuse();
        if (variant === 'cell') onCancel?.();
        else setOpen(false);
        return;
      }
      case 'Escape':
        e.preventDefault();
        e.stopPropagation();
        if (variant === 'cell') onCancel?.();
        else {
          setOpen(false);
          reset();
        }
        return;
      case 'Tab': {
        if (variant !== 'cell') return;
        e.preventDefault();
        if (typed || navigated) {
          const item = chosen();
          if (!item) return refuse();
          pick(item);
        }
        onTab?.(e.shiftKey ? -1 : 1);
        return;
      }
    }
  };

  return (
    <div ref={setAnchor} className={cx('relative', className)}>
      <input
        ref={input}
        role="combobox"
        aria-label={label}
        aria-expanded={open}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={open && activeItem ? `${listId}-${activeItem.value}` : undefined}
        aria-invalid={invalid || undefined}
        aria-describedby={ambiguous ? `${listId}-hint` : undefined}
        autoFocus={autoFocus || variant === 'cell'}
        disabled={disabled}
        placeholder={placeholder ?? current?.label}
        value={typed ? query : (current?.label ?? '')}
        onChange={(e) => {
          setTyped(true);
          setQuery(e.target.value);
          setActive(0);
          setNavigated(false);
          setAmbiguous(false);
          setOpen(true);
        }}
        onFocus={(e) => {
          // The shown label is selected, so typing replaces it; a typed first character (cell
          // variant) keeps the caret after it.
          const el = e.currentTarget;
          if (typed) el.setSelectionRange(el.value.length, el.value.length);
          else el.select();
        }}
        onClick={() => variant === 'field' && setOpen((o) => !o)}
        onKeyDown={onKeyDown}
        onBlur={() => {
          // Leaving keeps typed text only when it names exactly one option; anything else is dropped.
          const item = typed ? resolveTyped(items, query) : null;
          if (item && item.value !== value) return pick(item, 'blur');
          if (variant === 'cell') onCancel?.();
          else {
            setOpen(false);
            reset();
          }
        }}
        className={cx(
          // A label longer than the field ends in "…" (the list shows it whole).
          variant === 'cell' ? 'h-full w-full bg-transparent px-2 text-[length:inherit] outline-none' : cx(inputClass, 'pr-8 text-ellipsis'),
          invalid && 'border-danger',
        )}
      />
      {variant === 'field' ? <ChevronDown className="pointer-events-none absolute top-1/2 right-2.5 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" /> : null}
      <Floating anchor={anchor} open={open && !disabled} onClose={() => setOpen(false)} matchWidth role="presentation" restoreFocus={false} dismissable={false} className="min-w-56 py-1">
        {ambiguous ? (
          <p id={`${listId}-hint`} role="status" className="border-b border-line px-3 pt-1 pb-1.5 text-xs font-medium text-warning">
            {pickOne}
          </p>
        ) : null}
        <ul id={listId} role="listbox" aria-label={label} className="max-h-72 overflow-auto">
          {shown.length === 0 ? (
            <li role="presentation" className="px-3 py-2 text-sm text-ink-muted">
              {noMatches}
            </li>
          ) : (
            runs.map((run) => {
              // `i` stays the position in `shown`: the keys and the highlight never count a heading.
              const options = run.items.map((item, k) => {
                const i = run.start + k;
                return (
                  <li
                    key={item.value}
                    id={`${listId}-${item.value}`}
                    role="option"
                    aria-selected={item.value === value}
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => pick(item)}
                    onPointerMove={() => i !== activeIndex && setActive(i)}
                    ref={(el) => {
                      if (el && i === activeIndex) el.scrollIntoView?.({ block: 'nearest' });
                    }}
                    className={cx(
                      'flex cursor-pointer items-center gap-2 py-1.5 pr-3 text-sm',
                      !typed && item.depth ? 'pl-7' : 'pl-3',
                      i === activeIndex ? 'bg-selected' : '',
                    )}
                  >
                    <span className="min-w-0 flex-1 truncate">
                      {item.label}
                      {item.hint && (typed || !item.depth) ? <span className="ml-1.5 text-ink-muted">{item.hint}</span> : null}
                    </span>
                    {item.value === value ? <Check className="size-4 shrink-0 text-accent" aria-hidden="true" /> : null}
                  </li>
                );
              });
              if (run.group === undefined) return <Fragment key={`r${run.start}`}>{options}</Fragment>;
              const headingId = `${listId}-g${run.start}`;
              return (
                <li key={`g${run.start}`} role="group" aria-labelledby={headingId}>
                  <div
                    id={headingId}
                    role="presentation"
                    onPointerDown={(e) => e.preventDefault()}
                    className={cx('px-3 pb-1 text-xs font-medium text-ink-muted select-none', run.start > 0 ? 'mt-1 border-t border-line pt-2' : 'pt-1.5')}
                  >
                    {run.group}
                  </div>
                  <ul role="presentation">{options}</ul>
                </li>
              );
            })
          )}
        </ul>
      </Floating>
    </div>
  );
}
