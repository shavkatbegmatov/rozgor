/**
 * In-cell editors. Enter saves and moves down, Tab saves and moves sideways, Escape cancels, leaving
 * the cell saves. A refused value keeps the editor open with the reason under the cell (leaving the
 * cell then drops it). Values go to the draft only — nothing is sent until "Saqlash".
 *
 * One rule for every editor: typing into a cell changes that row only — the focused one — however
 * many rows are checked. (The screen commits through `commitCell`, which never looks at the
 * selection.) A value reaches several rows only through a gesture that is about the selection and
 * says how many rows it touches: the bulk panel (count on its button), Ctrl+D fill-down and a single
 * value pasted onto checked rows, Delete on checked rows, and the tools. Each of those reports the
 * count in a toast with an Undo action.
 */
import { useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react';
import type { Transaction } from '../../../api/types';
import { MAX_NOTE, fieldValue } from '../model/rules';
import { amountFields, initialText, parseText } from './fieldText';
import type { EditField, FieldValue } from '../model/types';
import { Combobox, type ChoiceItem } from '../ui/Combobox';
import { Floating } from '../ui/Floating';
import type { ExpertT } from '../i18n';

export type Move = 'down' | 'up' | 'right' | 'left' | 'none';

/** What the screen says to a value: null — taken; a sentence — refused. */
export type CommitResult = string | null;

export interface EditorProps {
  tx: Transaction;
  field: EditField;
  /** A typed character that started editing (replaces the value). */
  seed: string | null;
  timezone: string;
  choices: readonly ChoiceItem[];
  t: ExpertT;
  onCommit: (value: FieldValue, move: Move) => CommitResult;
  /** `blur`: focus left with a refused or unparsed value. */
  onCancel: (reason: 'escape' | 'blur', error?: string) => void;
  onMove: (move: Move) => void;
}

export function CellEditor(props: EditorProps) {
  const { field } = props;
  if (field === 'category' || field === 'account' || field === 'toAccount' || field === 'member') return <ChoiceEditor {...props} />;
  return <TextEditor {...props} />;
}

function TextEditor({ tx, field, seed, timezone, t, onCommit, onCancel }: EditorProps) {
  const [input, setInput] = useState<HTMLInputElement | null>(null);
  const [text, setText] = useState(() => seed ?? initialText(tx, field, timezone));
  const [error, setError] = useState<string | null>(null);
  const done = useRef(false);

  useLayoutEffect(() => {
    if (!input) return;
    input.focus();
    // A seeded editor continues after the typed character; otherwise the whole value is selected.
    if (seed === null) input.select();
    else input.setSelectionRange(input.value.length, input.value.length);
  }, [input, seed]);

  const commit = (move: Move): boolean => {
    const parsed = parseText(tx, field, text, timezone, t);
    if (!parsed.ok) {
      setError(parsed.error);
      return false;
    }
    const result = onCommit(parsed.value, move);
    if (result !== null) {
      setError(result);
      return false;
    }
    done.current = true;
    return true;
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      e.stopPropagation();
      commit(e.shiftKey ? 'up' : 'down');
    } else if (e.key === 'Tab') {
      e.preventDefault();
      e.stopPropagation();
      commit(e.shiftKey ? 'left' : 'right');
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      done.current = true;
      onCancel('escape');
    } else if ((e.key === 'ArrowUp' || e.key === 'ArrowDown') && field !== 'note') {
      // Spreadsheet habit: arrows leave a short value's cell (saving it).
      e.preventDefault();
      e.stopPropagation();
      commit(e.key === 'ArrowUp' ? 'up' : 'down');
    } else {
      e.stopPropagation();
    }
  };

  return (
    <>
      <input
        ref={setInput}
        aria-label={t(`expert.col.${field}`)}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${tx.id}-${field}-error` : undefined}
        value={text}
        maxLength={field === 'note' ? MAX_NOTE : 40}
        inputMode={amountFields.includes(field) ? 'decimal' : undefined}
        onChange={(e) => {
          setText(e.target.value);
          setError(null);
        }}
        onKeyDown={onKeyDown}
        onBlur={() => {
          if (done.current) return;
          const parsed = parseText(tx, field, text, timezone, t);
          if (!parsed.ok) return onCancel('blur', parsed.error);
          const result = onCommit(parsed.value, 'none');
          if (result !== null) onCancel('blur', result);
        }}
        className={`h-full w-full min-w-0 bg-transparent px-2 text-[length:inherit] tabular outline-none ${amountFields.includes(field) ? 'text-right' : ''}`}
      />
      <EditorError anchor={input} id={`${tx.id}-${field}-error`} error={error} />
    </>
  );
}

function ChoiceEditor({ tx, field, seed, timezone, choices, t, onCommit, onCancel, onMove }: EditorProps) {
  const [error, setError] = useState<string | null>(null);
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const value = fieldValue(tx, field, timezone);
  return (
    <div ref={setAnchor} className="h-full">
      <Combobox
        variant="cell"
        label={t(`expert.col.${field}`)}
        items={choices}
        value={typeof value === 'number' ? value : null}
        seed={seed}
        noMatches={t('expert.grid.noMatches')}
        pickOne={t('expert.combo.pickOne')}
        invalid={!!error}
        className="h-full"
        onPick={(picked, via) => {
          const result = onCommit(picked, 'none');
          if (result === null) return;
          // Picked on the way out: the editor is closing, so the refusal goes to the screen.
          if (via === 'blur') onCancel('blur', result);
          else setError(result);
        }}
        onCancel={() => onCancel('escape')}
        onTab={(dir) => onMove(dir === 1 ? 'right' : 'left')}
      />
      <EditorError anchor={anchor} id={`${tx.id}-${field}-error`} error={error} />
    </div>
  );
}

function EditorError({ anchor, id, error }: { anchor: HTMLElement | null; id: string; error: string | null }) {
  return (
    <Floating anchor={anchor} open={!!error} onClose={() => undefined} role="presentation" dismissable={false} restoreFocus={false} className="max-w-xs border-danger/40 bg-danger-soft px-3 py-2">
      <p id={id} role="alert" className="text-[0.8125rem] text-danger">
        {error}
      </p>
    </Floating>
  );
}
