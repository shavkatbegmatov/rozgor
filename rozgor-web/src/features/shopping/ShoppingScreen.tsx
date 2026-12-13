import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from 'react';
import { Link } from 'react-router';
import { useIsMutating } from '@tanstack/react-query';
import { Check, Plus, ShoppingCart, Trash2, X } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { useShoppingList } from '../../api/shopping';
import type { Member, ShoppingItem, ShoppingList, Transaction } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { errorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { ErrorState } from '../../ui/ErrorState';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold, useMembers } from '../households/current';
import { changedItemIds, shoppingWriteKey, useAddShoppingItems, useClearShopping, useDeleteShoppingItem, useUpdateShoppingItem } from './api';
import { useShopT, type ShopKey, type ShopT } from './i18n';
import { RecordSheet } from './RecordSheet';
import { ITEMS_PER_RECORD, TITLE_MAX, normalizeTitle, sections, splitTitles, suggestions, titleProblem, type TitleProblem } from './shoppingModel';

type Notice = { tone: 'info' | 'error'; text: string } | { tone: 'recorded'; tx: Transaction };

const TITLE_ERROR: Record<TitleProblem, ShopKey> = {
  required: 'shop.err.titleRequired',
  too_long: 'shop.err.titleTooLong',
  invalid: 'shop.err.titleInvalid',
};

/** A long title quoted in a message: the first 40 characters. */
const quote = (title: string) => {
  const chars = [...title];
  return chars.length > 40 ? `${chars.slice(0, 40).join('')}…` : title;
};

/** What went wrong with a mark, rename or delete — worded for the list. */
function itemErrorKey(error: unknown): ShopKey {
  if (error instanceof ApiError) {
    if (error.status === 404) return 'shop.err.gone';
    const field = (error.details?.fields as Record<string, string> | undefined)?.title;
    if (field === 'duplicate') return 'shop.err.duplicate';
    if (field === 'too_long') return 'shop.err.titleTooLong';
    if (field === 'required') return 'shop.err.titleRequired';
    if (field === 'invalid') return 'shop.err.titleInvalid';
  }
  return errorKey(error);
}

/**
 * «Xarid roʻyxati» (route /shopping): the household's shared list. Things to buy on top, bought ones
 * struck through below; a tap on the circle marks one bought (at once — put back if the server says
 * no), a tap on the title renames it. While the screen is open the list is asked again every 15 s
 * and on returning to the app, so a thing ticked off in the shop by another member shows up here.
 * The bought things become one expense («Xarajat qilib yozish») or leave without one («Yozmasdan
 * tozalash»). A viewer sees the list and changes nothing.
 */
export function ShoppingScreen() {
  const { t } = useShopT();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const canRead = current.can('ledger.read');
  const canWrite = current.can('tx.write');
  const writing = useIsMutating({ mutationKey: shoppingWriteKey(hid) }) > 0;
  const [recording, setRecording] = useState<ShoppingItem[] | null>(null);
  // Polling pauses while a write is on its way (its own refresh follows) and while the record sheet is open.
  const list = useShoppingList(hid, { enabled: canRead, live: !writing && recording === null });
  const [notice, setNotice] = useState<Notice | null>(null);

  if (!canRead) {
    return (
      <>
        <ScreenHeader title={t('shop.title')} back />
        <ErrorState messageKey="home.noLedgerAccess" />
      </>
    );
  }

  return (
    <>
      <ScreenHeader title={t('shop.title')} back />
      {list.isPending ? <ListSkeleton label={t('common.loading')} /> : null}
      {list.isError ? <ErrorState error={list.error} onRetry={() => void list.refetch()} /> : null}
      {list.isSuccess ? (
        <ListView
          hid={hid}
          list={list.data}
          canWrite={canWrite}
          notice={notice}
          setNotice={setNotice}
          onRecord={(bought) => {
            setNotice(null);
            setRecording(bought.slice(0, ITEMS_PER_RECORD));
          }}
        />
      ) : null}
      {recording && list.data ? (
        <RecordSheet
          hid={hid}
          snapshot={recording}
          list={list.data}
          onClose={() => setRecording(null)}
          onRecorded={(tx) => {
            setRecording(null);
            setNotice({ tone: 'recorded', tx });
          }}
        />
      ) : null}
    </>
  );
}

function ListView({
  hid,
  list,
  canWrite,
  notice,
  setNotice,
  onRecord,
}: {
  hid: number;
  list: ShoppingList;
  canWrite: boolean;
  notice: Notice | null;
  setNotice: (notice: Notice | null) => void;
  onRecord: (bought: ShoppingItem[]) => void;
}) {
  const { t } = useShopT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const { members } = useMembers();
  const update = useUpdateShoppingItem(hid, household.myMemberId);
  const remove = useDeleteShoppingItem(hid);
  const clear = useClearShopping(hid);
  const [clearing, setClearing] = useState(false);
  const { open, bought } = sections(list.items);
  const nameOf = (id: number | null) => members.find((m: Member) => m.id === id)?.displayName ?? '…';
  const fail = (error: unknown) => {
    haptic('error');
    setNotice({ tone: 'error', text: t(itemErrorKey(error)) });
  };

  const toggle = (item: ShoppingItem) => {
    haptic('selection');
    setNotice(null);
    void update.mutateAsync({ id: item.id, bought: item.boughtAt === null }).catch(fail);
  };
  const rename = (item: ShoppingItem, title: string) => {
    setNotice(null);
    void update.mutateAsync({ id: item.id, title }).catch(fail);
  };
  const del = (item: ShoppingItem) => {
    setNotice(null);
    void remove.mutateAsync(item.id).catch((error: unknown) => {
      // Already gone: that is what was asked.
      if (!(error instanceof ApiError && error.status === 404)) fail(error);
    });
  };
  const toClear = bought.slice(0, ITEMS_PER_RECORD);
  const confirmClear = () => {
    void clear.mutateAsync(toClear.map((i) => i.id)).then(
      () => {
        haptic('success');
        setClearing(false);
        setNotice({ tone: 'info', text: t('shop.clear.done') });
      },
      (error: unknown) => {
        haptic('error');
        if (changedItemIds(error)) {
          setClearing(false);
          setNotice({ tone: 'error', text: t('shop.clear.changed') });
        }
      },
    );
  };

  const row = (item: ShoppingItem) => (
    <ItemRow
      key={item.id}
      item={item}
      t={t}
      canWrite={canWrite}
      subtitle={item.boughtAt === null ? t('shop.addedBy', { name: nameOf(item.addedBy) }) : t('shop.boughtBy', { name: nameOf(item.boughtBy) })}
      onToggle={() => toggle(item)}
      onRename={(title) => rename(item, title)}
      onDelete={() => del(item)}
    />
  );

  return (
    <>
      {canWrite ? <AddForm hid={hid} list={list} /> : <p className="mb-4 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">{t('shop.readOnly')}</p>}

      {notice ? <NoticeBox notice={notice} onClose={() => setNotice(null)} /> : null}

      {list.items.length === 0 ? (
        <div className="flex flex-col items-center gap-3 px-6 py-10 text-center">
          <span className="inline-flex size-16 items-center justify-center rounded-full bg-accent-soft text-accent">
            <ShoppingCart size={30} aria-hidden="true" />
          </span>
          <p className="text-[17px] font-semibold">{t('shop.empty.title')}</p>
          <p className="max-w-sm text-[14px] text-ink-muted">{t(canWrite ? 'shop.empty.body' : 'shop.empty.readOnly')}</p>
        </div>
      ) : (
        <>
          <ItemSection title={t('shop.open')} count={open.length}>
            {open.length === 0 ? <p className="px-4 py-3 text-[15px] text-ink-muted">{t('shop.allBought')}</p> : <ul>{open.map(row)}</ul>}
          </ItemSection>
          {bought.length > 0 ? (
            <ItemSection title={t('shop.bought')} count={bought.length}>
              <ul>{bought.map(row)}</ul>
            </ItemSection>
          ) : null}
          <p className="-mt-3 mb-6 px-4 text-[13px] text-ink-muted">{t('shop.shared')}</p>
        </>
      )}

      {canWrite && bought.length > 0 ? (
        <StickyActions>
          <div className="flex flex-col gap-2 sm:flex-row-reverse">
            <Button className="min-h-12 text-[16px] sm:flex-1" onClick={() => onRecord(bought)}>
              {t('shop.record.open', { count: bought.length })}
            </Button>
            <Button variant="secondary" className="min-h-12" onClick={() => setClearing(true)}>
              {t('shop.clear.open')}
            </Button>
          </div>
        </StickyActions>
      ) : null}

      <ConfirmDialog
        open={clearing}
        title={t('shop.clear.title')}
        body={t('shop.clear.body', { count: toClear.length })}
        confirmLabel={t('shop.clear.confirm')}
        onConfirm={confirmClear}
        onCancel={() => {
          clear.reset();
          setClearing(false);
        }}
        loading={clear.isPending}
        error={clear.error && !changedItemIds(clear.error) ? t(errorKey(clear.error)) : null}
      />
    </>
  );
}

function ItemSection({ title, count, children }: { title: string; count: number; children: ReactNode }) {
  return (
    <section aria-label={title} className="mb-6">
      <h2 className="mb-1.5 flex gap-2 px-4 text-[13px] font-medium tracking-wide text-section-title uppercase">
        <span>{title}</span>
        <span className="tabular" aria-hidden="true">
          {count}
        </span>
      </h2>
      <div className="overflow-hidden rounded-2xl bg-surface">{children}</div>
    </section>
  );
}

function NoticeBox({ notice, onClose }: { notice: Notice; onClose: () => void }) {
  const { t } = useShopT();
  if (notice.tone === 'recorded') {
    return (
      <div role="status" className="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-accent-soft px-4 py-3 text-[14px]">
        <span className="flex-1">{t('shop.record.done', { amount: formatMoney(notice.tx.amountMinor, notice.tx.currency) })}</span>
        <Link to={`/tx/${notice.tx.id}`} className="inline-flex min-h-11 items-center font-medium text-link">
          {t('shop.record.openTx')}
        </Link>
      </div>
    );
  }
  return (
    <div
      role={notice.tone === 'error' ? 'alert' : 'status'}
      className={`mb-4 flex items-start gap-2 rounded-xl px-4 py-3 text-[14px] ${notice.tone === 'error' ? 'bg-surface text-danger' : 'bg-accent-soft text-ink'}`}
    >
      <span className="flex-1 py-0.5">{notice.text}</span>
      <button type="button" onClick={onClose} className="-my-2 -mr-2 inline-flex size-11 shrink-0 items-center justify-center rounded-full text-ink-muted hover:bg-surface-muted" aria-label={t('common.close')}>
        <X size={18} aria-hidden="true" />
      </button>
    </div>
  );
}

function ListSkeleton({ label }: { label: string }) {
  return (
    <div aria-busy="true" className="flex flex-col gap-3" role="status">
      <span className="sr-only">{label}</span>
      <div className="h-12 animate-pulse rounded-xl bg-surface" />
      <div className="mt-3 flex flex-col overflow-hidden rounded-2xl bg-surface">
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="flex min-h-14 items-center gap-3 px-4 [&+&]:border-t [&+&]:border-line">
            <span className="size-7 shrink-0 animate-pulse rounded-full bg-surface-muted" />
            <span className="h-4 w-2/5 animate-pulse rounded bg-surface-muted" />
          </div>
        ))}
      </div>
    </div>
  );
}

// ── Adding ─────────────────────────────────────────────────────────────────

/**
 * The field on top: «non, sut, tuxum» (or one per line) adds three things. Enter adds (Shift+Enter —
 * a new line); the field empties at once and keeps the focus, and gets the text back if the server
 * says no. «Tez-tez olinadi» chips add with one tap.
 */
function AddForm({ hid, list }: { hid: number; list: ShoppingList }) {
  const { t } = useShopT();
  const { haptic } = useShell();
  const add = useAddShoppingItems(hid);
  const field = useRef<HTMLTextAreaElement>(null);
  const fieldId = useId();
  const messageId = useId();
  const [text, setText] = useState('');
  const [message, setMessage] = useState<{ tone: 'error' | 'info'; text: string } | null>(null);
  const [adding, setAdding] = useState<ReadonlySet<string>>(() => new Set());
  const chips = suggestions(list).filter((title) => !adding.has(title));

  const send = (titles: string[], restore: string | null) => {
    const before = new Set(list.items.map((i) => i.id));
    setAdding((prev) => new Set([...prev, ...titles]));
    const done = () =>
      setAdding((prev) => {
        const next = new Set(prev);
        for (const title of titles) next.delete(title);
        return next;
      });
    void add.mutateAsync(titles).then(
      (items) => {
        done();
        haptic('light');
        const existed = items.filter((i) => before.has(i.id)).map((i) => i.title);
        setMessage(existed.length > 0 ? { tone: 'info', text: t('shop.add.existed', { titles: existed.map(quote).join(', ') }) } : null);
      },
      (error: unknown) => {
        done();
        haptic('error');
        if (restore !== null) setText((now) => (now === '' ? restore : now));
        setMessage({ tone: 'error', text: addErrorText(t, error, titles) });
      },
    );
  };

  const submit = () => {
    const result = splitTitles(text);
    if (!result.ok) {
      if (result.reason === 'empty') return;
      haptic('error');
      setMessage({
        tone: 'error',
        text:
          result.reason === 'too_many'
            ? t('shop.add.err.tooMany', { count: result.count })
            : t(result.reason === 'too_long' ? 'shop.add.err.tooLong' : 'shop.add.err.invalid', { title: quote(result.title) }),
      });
      return;
    }
    setText('');
    setMessage(null);
    field.current?.focus();
    send(result.titles, text);
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    submit();
  };
  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault();
      submit();
    }
  };

  return (
    <div className="mb-5 flex flex-col gap-3">
      <form onSubmit={onSubmit} className="flex flex-col gap-1.5">
        <label htmlFor={fieldId} className="sr-only">
          {t('shop.add.label')}
        </label>
        <div className="flex items-end gap-2">
          <textarea
            ref={field}
            id={fieldId}
            rows={Math.min(4, Math.max(1, text.split('\n').length))}
            value={text}
            onChange={(e) => {
              setText(e.target.value);
              if (message?.tone === 'error') setMessage(null);
            }}
            onKeyDown={onKeyDown}
            placeholder={t('shop.add.placeholder')}
            autoComplete="off"
            enterKeyHint="done"
            aria-describedby={message ? messageId : `${fieldId}-hint`}
            aria-invalid={message?.tone === 'error' ? true : undefined}
            className="min-h-12 min-w-0 flex-1 resize-none rounded-xl border border-line bg-surface px-4 py-3 text-[16px] leading-6 text-ink outline-none placeholder:text-ink-muted focus:border-accent"
          />
          <button type="submit" aria-label={t('shop.add.submit')} className="inline-flex size-12 shrink-0 items-center justify-center rounded-xl bg-accent text-accent-ink hover:brightness-[1.06] active:brightness-95">
            <Plus size={24} aria-hidden="true" />
          </button>
        </div>
        {message ? (
          <p id={messageId} role={message.tone === 'error' ? 'alert' : 'status'} className={`px-1 text-[13px] ${message.tone === 'error' ? 'text-danger' : 'text-ink-muted'}`}>
            {message.text}
          </p>
        ) : (
          <p id={`${fieldId}-hint`} className="px-1 text-[13px] text-ink-muted">
            {t('shop.add.hint')}
          </p>
        )}
      </form>

      {chips.length > 0 ? (
        <div className="flex flex-col gap-1.5">
          <h2 className="px-1 text-[13px] font-medium tracking-wide text-section-title uppercase">{t('shop.frequent')}</h2>
          <ul className="flex flex-wrap gap-2">
            {chips.map((title) => (
              <li key={title}>
                <button
                  type="button"
                  aria-label={t('shop.frequent.add', { title })}
                  onClick={() => send([title], null)}
                  className="inline-flex min-h-11 items-center gap-1.5 rounded-full border border-line bg-surface px-3.5 text-[15px] hover:bg-surface-muted"
                >
                  <Plus size={16} className="text-accent" aria-hidden="true" />
                  {title}
                </button>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  );
}

function addErrorText(t: ShopT, error: unknown, titles: readonly string[]): string {
  if (error instanceof ApiError) {
    if (error.code === 'limit_reached') return t('shop.add.err.limit');
    const fields = (error.details?.fields ?? {}) as Record<string, string>;
    for (const [key, reason] of Object.entries(fields)) {
      const title = titles[Number(key.split('.')[1])];
      if (title === undefined) continue;
      if (reason === 'too_long') return t('shop.add.err.tooLong', { title: quote(title) });
      if (reason === 'invalid') return t('shop.add.err.invalid', { title: quote(title) });
    }
  }
  return t(errorKey(error));
}

// ── One thing ──────────────────────────────────────────────────────────────

function ItemRow({
  item,
  t,
  canWrite,
  subtitle,
  onToggle,
  onRename,
  onDelete,
}: {
  item: ShoppingItem;
  t: ShopT;
  canWrite: boolean;
  subtitle: string;
  onToggle: () => void;
  onRename: (title: string) => void;
  onDelete: () => void;
}) {
  const bought = item.boughtAt !== null;
  const [editing, setEditing] = useState(false);
  const titleButton = useRef<HTMLButtonElement>(null);
  const refocus = useRef(false);

  useEffect(() => {
    if (!editing && refocus.current) {
      refocus.current = false;
      titleButton.current?.focus();
    }
  }, [editing]);

  const finish = (byKeyboard: boolean) => {
    refocus.current = byKeyboard;
    setEditing(false);
  };

  return (
    <li className="flex min-h-14 items-center gap-1 pr-1 pl-1.5 [&+&]:border-t [&+&]:border-line">
      <label className={`flex size-11 shrink-0 items-center justify-center rounded-full ${canWrite ? 'cursor-pointer' : 'cursor-default'}`}>
        <input type="checkbox" className="peer sr-only" checked={bought} disabled={!canWrite} onChange={onToggle} aria-label={item.title} />
        <span
          aria-hidden="true"
          className={
            'flex size-7 items-center justify-center rounded-full border-2 transition-colors peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-accent ' +
            (bought ? 'border-accent bg-accent text-accent-ink' : 'border-ink-muted/60 bg-surface') +
            (canWrite ? '' : ' opacity-60')
          }
        >
          {bought ? <Check size={16} strokeWidth={3} /> : null}
        </span>
      </label>
      <div className="min-w-0 flex-1 py-1.5">
        {editing ? (
          <RenameField
            item={item}
            t={t}
            onSave={(title, byKeyboard) => {
              onRename(title);
              finish(byKeyboard);
            }}
            onCancel={finish}
          />
        ) : (
          <>
            {canWrite ? (
              <button
                ref={titleButton}
                type="button"
                onClick={() => setEditing(true)}
                aria-label={t('shop.rename', { title: item.title })}
                className={`block w-full truncate rounded text-left text-[16px] ${bought ? 'text-ink-muted line-through' : 'text-ink'}`}
              >
                {item.title}
              </button>
            ) : (
              <p className={`truncate text-[16px] ${bought ? 'text-ink-muted line-through' : 'text-ink'}`}>{item.title}</p>
            )}
            <p className="truncate text-[13px] text-ink-muted">{subtitle}</p>
          </>
        )}
      </div>
      {canWrite && !editing ? (
        <button type="button" onClick={onDelete} aria-label={t('shop.delete', { title: item.title })} className={`${iconButton} shrink-0 text-ink-muted`}>
          <Trash2 size={18} aria-hidden="true" />
        </button>
      ) : null}
    </li>
  );
}

/** The title in place: Enter saves, Escape cancels; leaving the field saves a valid change. */
function RenameField({ item, t, onSave, onCancel }: { item: ShoppingItem; t: ShopT; onSave: (title: string, byKeyboard: boolean) => void; onCancel: (byKeyboard: boolean) => void }) {
  const [value, setValue] = useState(item.title);
  const [problem, setProblem] = useState<TitleProblem | null>(null);
  const closed = useRef(false);
  const errorId = useId();

  const commit = (byKeyboard: boolean) => {
    if (closed.current) return;
    const title = normalizeTitle(value);
    const found = title === item.title ? null : titleProblem(title);
    if (found && byKeyboard) return setProblem(found);
    closed.current = true;
    if (title === item.title || found) onCancel(byKeyboard);
    else onSave(title, byKeyboard);
  };

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        commit(true);
      }}
    >
      <input
        autoFocus
        value={value}
        maxLength={TITLE_MAX}
        aria-label={t('shop.renameLabel')}
        aria-invalid={problem ? true : undefined}
        aria-describedby={problem ? errorId : undefined}
        enterKeyHint="done"
        autoComplete="off"
        onChange={(e) => {
          setValue(e.target.value);
          setProblem(null);
        }}
        onBlur={() => commit(false)}
        onKeyDown={(e) => {
          if (e.key !== 'Escape') return;
          e.preventDefault();
          e.stopPropagation();
          closed.current = true;
          onCancel(true);
        }}
        className="min-h-11 w-full rounded-lg border border-accent bg-surface px-2 text-[16px] text-ink outline-none"
      />
      {problem ? (
        <p id={errorId} role="alert" className="px-1 pt-1 text-[13px] text-danger">
          {t(TITLE_ERROR[problem])}
        </p>
      ) : null}
    </form>
  );
}
