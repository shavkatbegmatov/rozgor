/**
 * The expert workbench: every transaction of a period in one grid, edited like a spreadsheet into a
 * draft, and written in one atomic batch ("Saqlash"). The screen owns the state — period (URL), data,
 * draft (reducer, undo/redo), view preferences (this device), filters, selection, cursor and editor —
 * and wires the pieces: TopBar, FilterRail, TxGrid, SidePanel, StatusBar.
 *
 * Nothing financial is stored: the draft lives in memory (draftMemory keeps it across a Back and
 * forth), view preferences in localStorage.
 */
import { Suspense, lazy, useCallback, useDeferredValue, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState, type ReactNode } from 'react';
import { flushSync } from 'react-dom';
import { useNavigate, useSearchParams } from 'react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CalendarX2, CircleAlert, Filter, MousePointerClick, Scale, SearchX } from 'lucide-react';
import { useApi } from '../../api/ApiContext';
import { ApiError, unwrap } from '../../api/errors';
import { ledgerKeys, useAdjustAccount, useSetTransactionBalance } from '../../api/ledger';
import { queryKeys } from '../../api/queries';
import type { Transaction, TransactionBatchResult } from '../../api/types';
import { errorKey, isOutOfRange } from '../../lib/errorMessage';
import { uuid } from '../../lib/uuid';
import { Spinner } from '../../ui/Spinner';
import { useCurrentHousehold } from '../households/current';
import { useLookups } from '../transactions/lookups';
import { dropDraft, keepDraft, ownDraft, readTools, saveInFlight, settleDraft, takeDraft, trackSave, writeTools, type ToolMemory } from './data/draftMemory';
import { LARGE_BATCH, saveParts, type Compiled, type PartRun, type Refused } from './data/saveParts';
import { sendBatch } from './data/sendBatch';
import { readStatement, writeStatement } from './data/statementMemory';
import { TooManyRowsError, MAX_ROWS, useExpertData } from './data/useExpertData';
import { useCheckpointLists } from './data/useCheckpoints';
import { useExpertT } from './i18n';
import { accountLabel, amountStats, arrange, resortRows, sortRows, toggleSort, withCheckpoints, type ArrangeContext, type SortCache, type SortColumn } from './model/arrange';
import { projectGridBalances } from './model/balances';
import { COLUMN, FIELD_COLUMN, RECONCILE_DROP, fitColumns, layoutColumns, moveColumn, type ColumnId, type ColumnPrefs } from './model/columns';
import {
  EMPTY_DRAFT,
  buildAdd,
  buildAddRows,
  buildDiscard,
  buildEdit,
  buildFill,
  buildKeepTheirs,
  buildNote,
  buildReapply,
  buildRevert,
  buildSet,
  buildSetType,
  buildShiftDays,
  buildStageDelete,
  buildToggleDelete,
  canRedo,
  canUndo,
  deriveRows,
  draftCounts,
  draftReducer,
  effectiveOf,
  hasChanges,
  isConflict,
  summarize,
  topUndoId,
  type Built,
  type DeriveCache,
  type DraftState,
  type Entry,
  type GridRow,
  type NewRowContext,
  type Proposal,
  type SkipReason,
  type Summary,
  type DraftAction,
} from './model/draft';
import { EMPTY_FILTERS, activeFilterCount, applyFilters, compileFilters, createSearchIndex, facetCounts, isTouched, type Filters } from './model/filter';
import { altLabel, globalAction, modLabel, type GlobalAction } from './model/keys';
import { checkpointRefs, checkpointsIn, intervalPeriod, markImpact, rowMarks, type MarkContext, type MarkImpact, type RowMarks } from './model/marks';
import { PANEL, RAIL, effectiveScale, headerHeight, px, rowHeight, tierOf } from './model/layout';
import { MAX_OPS, closure, compileOps, needsConfirm, nextPart, opCounts, splitParts, type OpCounts } from './model/ops';
import { checkBatch, unlisted, type RowNow } from './model/verify';
import {
  canStepForward,
  homePeriod,
  openingPeriod,
  periodBounds,
  periodFromParams,
  presetPeriod,
  samePeriod,
  stepPeriod,
  todayIn,
  type Period,
  type PresetId,
} from './model/period';
import { isPanelOpen, isRailOpen, loadPrefs, panelWidthOf, savePrefs, type PanelTab, type ViewPrefs } from './model/prefs';
import { MAX_NOTE, accountChoices, canEdit, categoryChoices, categoryTree, readOnlyReason, type RulesContext } from './model/rules';
import { classifySaveError, refersToGone, type RowError } from './model/saveErrors';
import { toTsv, text as tsvText } from './model/tsv';
import { NEW_TYPES, newKey, serverKey, type EditField, type FieldValue, type NewType, type NewValues, type RowKey } from './model/types';
import { confirmNoticeText, confirmRequests } from './model/confirmations';
import { newRowValues, type NewRowPrefillContext } from './tools/newRow';
import { parseTsv } from './tools/paste/cells';
import { createNameIndex } from './tools/paste/names';
import { pastedValue, type CellPasteError } from './tools/paste/singleCell';
import { IMPORT_FIELDS, type LocaleWords } from './tools/paste/importRows';
import { DEFAULT_DUP_OPTIONS, findDuplicates, keepOnly, type DupGroup, type DupOptions } from './tools/duplicates';
import { buildMerge, buildSplit, mergeBlock, mergeKeeper, splitBlock, type MergeBlock, type MergePlan, type SplitPart } from './tools/splitMerge';
import { accountRows, adjustmentTarget, checkCheckpoints, reconcile } from './tools/reconcile';
import { ToolsHome } from './tools/ToolsHome';
import { DuplicatesView } from './tools/DuplicatesView';
import { ReconcileView, type AdjustAsk, type StatementState } from './tools/ReconcileView';
import { ImportDialog, type ImportChoices } from './tools/ImportDialog';
import { SplitDialog } from './tools/SplitDialog';
import { MergeDialog } from './tools/MergeDialog';
import type { StatementHost } from './tools/statement/view';
import type { RecurringShow } from './tools/RecurringView';
import { TopBar } from './chrome/TopBar';
import { PeriodControl } from './chrome/PeriodControl';
import { ColumnsMenu, ViewMenu } from './chrome/ViewMenu';
import { StatusBar } from './chrome/StatusBar';
import { DiscardDialog, SaveConfirmDialog, ShortcutSheet, UnsavedDialog } from './chrome/dialogs';
import { FilterRail, FoldedRail } from './panels/FilterRail';
import { SidePanel } from './panels/SidePanel';
import { Inspector } from './panels/Inspector';
import { BulkEdit, type BulkAction } from './panels/BulkEdit';
import { ChangesPanel } from './panels/ChangesPanel';
import { SummaryPanel } from './panels/SummaryPanel';
import { TxGrid, type CheckpointMark, type EditState, type GridCommand, type SelectMode } from './table/TxGrid';
import { cellTsv, type FormatContext } from './table/format';
import { indexItems, isCheckpointKey, isGroupKey, isLineKey, moveCursor, rangeKeys, type Cursor } from './table/navigation';
import type { Move } from './table/editors';
import type { ChoiceItem } from './ui/Combobox';
import { Splitter } from './ui/Splitter';
import { ToastView } from './ui/Toast';
import { useToast } from './ui/useToast';
import { useStable } from './ui/useStable';
import { Btn, EmptyState } from './ui/primitives';

const NO_KEYS: ReadonlySet<RowKey> = new Set();
/** A field that takes typing (a checkbox does not). */
const EDITABLE = 'input:not([type="checkbox"]):not([type="radio"]), textarea, select, [contenteditable="true"]';
const MOVES: Record<Exclude<Move, 'none'>, [number, number]> = { down: [1, 0], up: [-1, 0], right: [0, 1], left: [0, -1] };
/** After a batch that did not come back written: at most this many rows outside the list are looked up one by one. */
const LOOKUP_MAX = 25;
/** What a look at the rows after an unwritten batch found (see `settleAfter`). */
type Settled = { kind: 'saved' | 'told' | 'unreachable' | 'unknown' | 'pending'; tail: string };

type Dialog =
  | { kind: 'help' }
  | { kind: 'discard' }
  | { kind: 'leave' }
  /** `preset`: the period was chosen by that name (remembered once the change goes through). */
  | { kind: 'period'; next: Period; preset: PresetId | null }
  /** A large or deleting save waits for a yes; `then`: what the step that asked for it does next. */
  | { kind: 'save'; only?: readonly RowKey[]; counts: OpCounts; parts: number; notice: string | null; impact: MarkImpact; then?: (ok: boolean) => void }
  | null;
/** A save sent and written (true), refused or failed (false), or waiting for the confirmation dialog. */
type SaveOutcome = boolean | 'asked';
/** What the "Vositalar" tab shows: the list, the duplicates, the recurring series, or a reconciliation (which also drives the grid). */
type ToolView = { kind: 'home' } | { kind: 'dup' } | { kind: 'recur' } | { kind: 'rec'; accountId: number };
type ToolDialog = { kind: 'import'; text: string | null } | { kind: 'split'; key: RowKey } | { kind: 'merge'; keys: RowKey[] } | { kind: 'statement' } | null;
const NO_CHECKPOINTS: ReadonlyMap<RowKey, bigint> = new Map();
// "Bank koʻchirmasi": the dialog, the file readers and the statement model are their own chunk.
const StatementDialog = lazy(() => import('./tools/statement/StatementDialog'));
// "Muntazam toʻlovlar": the view, its model and the rule form are their own chunk too.
const RecurringView = lazy(() => import('./tools/RecurringView'));

export function ExpertScreen({ viewport }: { viewport: number }) {
  const { t, locale } = useExpertT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const hid = household.id;
  const myMemberId = household.myMemberId;
  const userId = current.me.user.id;
  const lookups = useLookups();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { client } = useApi();
  const platform = typeof navigator === 'undefined' ? '' : navigator.platform;
  const mod = modLabel(platform);
  const alt = altLabel(platform);

  // ── View preferences (this device) ────────────────────────────────────────
  const [prefs, setPrefs] = useState<ViewPrefs>(loadPrefs);
  useEffect(() => {
    const handle = setTimeout(() => savePrefs(prefs), 250);
    return () => clearTimeout(handle);
  }, [prefs]);
  const patchPrefs = useCallback((patch: Partial<ViewPrefs>) => setPrefs((p) => ({ ...p, ...patch })), []);
  const scale = effectiveScale(prefs.scale, viewport);
  const tier = tierOf(viewport, scale);
  const compact = tier === 'compact';
  const rowH = rowHeight(prefs.density, scale);
  const headH = headerHeight(scale);
  const [toolView, setToolView] = useState<ToolView>({ kind: 'home' });
  const recAccountId = toolView.kind === 'rec' ? toolView.accountId : null;
  // The reconciliation adds its "Qoldiq" column after the amount.
  const laid = useMemo(() => layoutColumns(prefs.columns, tier, recAccountId !== null), [prefs.columns, tier, recAccountId]);
  // A reconciliation on a compact screen leaves out the less needed columns so the essential ones
  // fit the grid without scrolling sideways (the grid's measured width; one pixel for rounding).
  const [gridWidth, setGridWidth] = useState(0);
  const columns = useMemo(
    () => (recAccountId !== null && compact && gridWidth > 0 ? fitColumns(laid, gridWidth - 1, scale, RECONCILE_DROP) : laid),
    [laid, recAccountId, compact, gridWidth, scale],
  );

  // Everything is sized in rem: the scale is the root font size while the workbench is open.
  useLayoutEffect(() => {
    const root = document.documentElement;
    const previous = root.style.fontSize;
    root.style.fontSize = `${scale}%`;
    return () => {
      root.style.fontSize = previous;
    };
  }, [scale]);

  // ── Period (URL) and data ─────────────────────────────────────────────────
  // The period is the screen's state; the URL only mirrors it, replacing its history entry — so Back
  // and Forward never step between periods (each step would drop the edits of rows it hides). A URL
  // changed from outside (a link, Forward into an old entry) is a period change like any other: with
  // unsaved changes it asks first (see "the URL asks for another period" below). Opening without one
  // takes the kept draft's period, else the preset last chosen by name (as of today), else the default.
  const [params, setParams] = useSearchParams();
  const [kept] = useState(() => takeDraft(userId, hid));
  const today = todayIn(new Date(), timezone);
  const [period, setPeriod] = useState<Period>(() => openingPeriod(params, kept?.period ?? null, prefs.periodPreset, today));
  const [periodOpen, setPeriodOpen] = useState(false);
  useEffect(() => {
    if (params.get('from') !== period.from || params.get('to') !== period.to) setParams({ from: period.from, to: period.to }, { replace: true });
  }, [params, period, setParams]);
  const bounds = useMemo(() => periodBounds(period, timezone), [period, timezone]);
  const data = useExpertData(hid, bounds);

  // ── Draft ─────────────────────────────────────────────────────────────────
  const [draft, dispatch] = useReducer(draftReducer, kept?.state ?? EMPTY_DRAFT);
  const [fed, setFed] = useState<readonly Transaction[] | undefined>(undefined);
  if (data.data && !data.isPlaceholderData && data.data !== fed) {
    setFed(data.data);
    dispatch({ type: 'server', rows: data.data });
  }
  const { toast, show, dismiss } = useToast(() => (kept ? { text: t('expert.restored'), tone: 'info' } : null));

  // What a refetch did to the draft — told once per refetch (quiet for the refetch a save asked for).
  const [seenRebase, setSeenRebase] = useState(draft.rebase?.seq ?? 0);
  const [quietThrough, setQuietThrough] = useState(0);
  if (draft.rebase && draft.rebase.seq !== seenRebase) {
    setSeenRebase(draft.rebase.seq);
    if (draft.rebase.seq > quietThrough) {
      if (draft.rebase.conflicts > 0) show(t('expert.rebase.conflicts', { count: draft.rebase.conflicts }), 'error');
      else if (draft.rebase.dropped > 0) show(t('expert.rebase.dropped', { count: draft.rebase.dropped }), 'info');
    }
  }

  const draftRef = useRef(draft);
  const periodRef = useRef(period);
  const leaving = useRef<'keep' | 'drop'>('keep');
  useLayoutEffect(() => {
    draftRef.current = draft;
    periodRef.current = period;
  });
  // A save in parts sends no further part once its screen is gone: the rest waits in the kept draft.
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  // Leaving by any route keeps an unsaved draft in memory for the way back (unless told to drop it).
  useEffect(
    () => () => {
      if (leaving.current === 'drop') dropDraft(userId, hid);
      else keepDraft(userId, hid, periodRef.current, draftRef.current);
    },
    [userId, hid],
  );
  const dirty = hasChanges(draft);
  useEffect(() => {
    if (!dirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [dirty]);

  // ── Contexts ──────────────────────────────────────────────────────────────
  const rulesCtx = useMemo<RulesContext>(
    () => ({ myMemberId, timezone, now: () => new Date(), account: lookups.account, category: lookups.category, member: lookups.member }),
    [myMemberId, timezone, lookups.account, lookups.category, lookups.member],
  );
  const newCtx = useMemo<NewRowContext>(() => ({ myMemberId, now: () => new Date(), account: lookups.account }), [myMemberId, lookups.account]);
  const fmt = useMemo<FormatContext>(
    () => ({ t, timezone, account: lookups.account, category: lookups.category, member: lookups.member }),
    [t, timezone, lookups.account, lookups.category, lookups.member],
  );
  const arrangeCtx = useMemo<ArrangeContext>(
    () => ({
      ...fmt,
      collator: new Intl.Collator(locale === 'ru' ? 'ru' : 'uz', { sensitivity: 'base', numeric: true }),
      typeLabel: (type) => t(`tx.type.${type}`),
      sourceLabel: (source) => t(`expert.source.${source}`),
    }),
    [fmt, locale, t],
  );

  // ── Rows → filtered → sorted → grouped ────────────────────────────────────
  const [cache] = useState<DeriveCache>(() => new Map());
  const rows = useMemo(() => deriveRows(draft, cache, newCtx), [draft, cache, newCtx]);
  const rowByKey = useMemo(() => new Map(rows.map((r) => [r.key, r] as const)), [rows]);
  const [filters, setFilters] = useState<Filters>(EMPTY_FILTERS);
  const deferredFilters = useDeferredValue(filters);
  const searchIndex = useMemo(() => createSearchIndex(lookups), [lookups]);
  const predicate = useMemo(() => compileFilters(deferredFilters, lookups.categories, searchIndex, lookups.accounts), [deferredFilters, lookups.categories, searchIndex, lookups.accounts]);

  // ── Reconciliation: the account's statement over the period ───────────────
  const statementQuery = useQuery({
    queryKey: [...ledgerKeys.all(hid), 'statement', recAccountId, bounds.from, bounds.to],
    queryFn: async ({ signal }) =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/accounts/{accountId}/statement', {
          params: { path: { householdId: hid, accountId: recAccountId ?? 0 }, query: { from: bounds.from, to: bounds.to } },
          signal,
        }),
      ),
    enabled: recAccountId !== null,
    // Too many lines for the range is an answer, not a hiccup.
    retry: (count, error) => !isOutOfRange(error) && count < 2,
  });
  const rec = useMemo(() => (recAccountId !== null && statementQuery.data ? reconcile(rows, recAccountId, statementQuery.data) : null), [rows, recAccountId, statementQuery.data]);
  // While the statement loads, the grid already shows the account's rows in time order.
  const recKeys = useMemo(() => (recAccountId === null ? null : (rec?.order ?? accountRows(rows, recAccountId).map((r) => r.key))), [recAccountId, rec, rows]);

  const filtered = useMemo(() => {
    const shown = applyFilters(rows, predicate);
    if (!recKeys) return shown;
    const inAccount = new Set(recKeys);
    return shown.filter((r) => inAccount.has(r.key));
  }, [rows, predicate, recKeys]);
  // A reconciliation keeps time order (its balance runs in it); the date header only flips it.
  const [recDesc, setRecDesc] = useState(false);
  // An edit that cannot move a row (a note under a date sort) keeps the last order: no full re-sort.
  const [sortCache] = useState<SortCache>(() => ({ last: null }));
  const sorted = useMemo((): readonly GridRow[] => {
    if (!recKeys) return resortRows(sortCache, filtered, prefs.sort, arrangeCtx);
    const position = new Map(recKeys.map((k, i) => [k, i] as const));
    const sign = recDesc ? -1 : 1;
    return [...filtered].sort((a, b) => sign * (position.get(a.key)! - position.get(b.key)!));
  }, [filtered, recKeys, recDesc, prefs.sort, arrangeCtx, sortCache]);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const groupBy = recKeys ? 'none' : prefs.groupBy;

  // ── Reconciliation marks and durable checkpoints ──────────────────────────
  // (The cursor is declared here: the inspected row's marks are read with the lists.)
  const [cursor, setCursor] = useState<Cursor | null>(null);
  // Untouched rows show the server's word; a row the draft changes is judged against its accounts'
  // checkpoints. So the lists are read for the accounts a change may cost a mark on (those with a
  // reconciled period, while there is a draft), the reconciliation's account (its lines in the grid)
  // and the inspected row's marked accounts. A stable key: the same set reads the same queries.
  const subjectMarked = (cursor && !isLineKey(cursor.key) ? rowByKey.get(cursor.key)?.saved?.reconciled : undefined) ?? [];
  const markKey = [
    ...new Set([
      ...(dirty ? lookups.accounts.filter((a) => a.reconciledUntil !== null).map((a) => a.id) : []),
      ...(recAccountId !== null ? [recAccountId] : []),
      ...subjectMarked.map((m) => m.accountId),
    ]),
  ]
    .sort((a, b) => a - b)
    .join(',');
  const markAccounts = useMemo(() => (markKey ? markKey.split(',').map(Number) : []), [markKey]);
  const checkpointLists = useCheckpointLists(hid, markAccounts);
  const accountOf = lookups.account;
  const markCtx = useMemo<MarkContext>(
    () => ({
      checkpoints: checkpointRefs(checkpointLists),
      reconciledUntil: (id) => {
        const until = accountOf(id)?.reconciledUntil;
        return until ? Date.parse(until) : null;
      },
    }),
    [checkpointLists, accountOf],
  );
  // Rows are kept between renders while unchanged: each is read once per context.
  const marksOf = useMemo(() => {
    const seen = new WeakMap<GridRow, RowMarks>();
    return (row: GridRow): RowMarks => {
      let marks = seen.get(row);
      if (!marks) {
        marks = rowMarks(row, markCtx);
        seen.set(row, marks);
      }
      return marks;
    };
  }, [markCtx]);
  const checkpointAtOf = (accountId: number, checkpointId: number) => checkpointLists.get(accountId)?.find((c) => c.id === checkpointId)?.at ?? null;
  const preferredBalanceAccountId = recAccountId ?? (filters.accounts.length === 1 ? filters.accounts[0]! : null);
  const gridBalances = useMemo(
    () => projectGridBalances(rows, rec, preferredBalanceAccountId, (id) => accountOf(id)?.currency ?? household.baseCurrency),
    [rows, rec, preferredBalanceAccountId, accountOf, household.baseCurrency],
  );
  const setBalanceMut = useSetTransactionBalance(hid);
  const verifyRowBalance = useCallback(
    async (txId: number, accountId: number, verified: boolean) => {
      try {
        await setBalanceMut.mutateAsync({ txId, accountId, body: { verified } });
      } catch (err) {
        show(t(errorKey(err)), 'error');
      }
    },
    [setBalanceMut, show, t],
  );
  // In a reconciliation the account's checkpoints inside the period are lines between its rows.
  const recList = recAccountId !== null ? checkpointLists.get(recAccountId) : undefined;
  const recLines = useMemo(() => (recList ? checkpointsIn(recList, bounds) : null), [recList, bounds]);
  const [pickedCheckpoint, setPickedCheckpoint] = useState<number | null>(null);

  const items = useMemo(
    () => (recKeys && recLines ? withCheckpoints(sorted, recLines, recDesc) : arrange(sorted, groupBy, collapsed, prefs.sort, arrangeCtx)),
    [recKeys, recLines, recDesc, sorted, groupBy, collapsed, prefs.sort, arrangeCtx],
  );
  const itemIndex = useMemo(() => indexItems(items), [items]);
  const facets = useMemo(() => facetCounts(rows, lookups.accounts), [rows, lookups.accounts]);
  const touched = useMemo(() => sortRows(rows.filter(isTouched), prefs.sort, arrangeCtx), [rows, prefs.sort, arrangeCtx]);
  const counts = useMemo(() => draftCounts(draft), [draft]);
  // Both walk the undo stacks (up to 200 commands): once per draft, not once per render.
  const undoable = useMemo(() => canUndo(draft), [draft]);
  const redoable = useMemo(() => canRedo(draft), [draft]);
  const draftCount = counts.changed + counts.deleted + counts.created;

  // ── Selection, cursor, editor ─────────────────────────────────────────────
  const [anchor, setAnchor] = useState<string | null>(null);
  const [checked, setChecked] = useState<ReadonlySet<RowKey>>(NO_KEYS);
  const [editing, setEditing] = useState<EditState | null>(null);
  // A save started before a Back and still on its way holds this workbench too, until it ends.
  const [saving, setSaving] = useState(() => saveInFlight(userId, hid) !== null);
  const inFlight = useRef(saving);
  const [saveProgress, setSaveProgress] = useState<{ done: number; total: number } | null>(null);
  useEffect(() => {
    const pending = saveInFlight(userId, hid);
    if (!pending) return;
    let alive = true;
    const done = () => {
      if (!alive) return;
      inFlight.current = false;
      setSaving(false);
    };
    pending.then(done, done);
    return () => {
      alive = false;
    };
  }, [userId, hid]);
  // A save's result reaches the draft through here, even one started by a workbench since left.
  useEffect(
    () =>
      ownDraft(userId, hid, (action, note) => {
        dispatch(action);
        if (note) show(note.text, note.tone);
      }),
    [userId, hid, show],
  );
  const [savedErrors, setSavedErrors] = useState<ReadonlyMap<RowKey, { error: RowError; entry: Entry | null }>>(new Map());
  const [dialog, setDialog] = useState<Dialog>(null);

  // The URL asks for another period (history, a link): taken at once when there is nothing unsaved,
  // otherwise asked like any period change — the URL goes back to the period shown meanwhile.
  const [seenParams, setSeenParams] = useState(params);
  if (params !== seenParams) {
    setSeenParams(params);
    const asked = params.has('from') ? (periodFromParams(params) ?? homePeriod(prefs.periodPreset, today)) : null;
    if (asked && !samePeriod(asked, period)) {
      if (hasChanges(draft)) setDialog({ kind: 'period', next: asked, preset: null });
      else setPeriod(asked);
    }
  }
  const gridEl = useRef<HTMLDivElement | null>(null);
  const searchEl = useRef<HTMLInputElement | null>(null);
  const setGridEl = useCallback((el: HTMLDivElement | null) => {
    gridEl.current = el;
  }, []);

  // The selection never reaches past the view: rows a filter, the search or a reconciliation hides
  // are unchecked (and the count follows), so a gesture on "the selection" never touches a row out of
  // sight. Rows of a collapsed group are in the view; its header shows how many of them are checked.
  const shownKeys = useMemo(() => new Set(filtered.map((r) => r.key)), [filtered]);
  if (checked.size > 0 && [...checked].some((k) => !shownKeys.has(k))) setChecked(new Set([...checked].filter((k) => shownKeys.has(k))));
  const checkedKeys = useMemo(() => sorted.filter((r) => checked.has(r.key)).map((r) => r.key), [sorted, checked]);
  const checkedAll = useMemo(() => [...checked].filter((k) => shownKeys.has(k)), [checked, shownKeys]);
  const cursorRow = cursor && !isLineKey(cursor.key) ? (rowByKey.get(cursor.key) ?? null) : null;
  const subject = checkedAll.length >= 2 ? null : (cursorRow ?? (checkedAll[0] ? (rowByKey.get(checkedAll[0]) ?? null) : null));
  // A save error stays on its row until the row's draft changes.
  const errors = useMemo(() => {
    const map = new Map<RowKey, RowError>();
    for (const [key, e] of savedErrors) if ((draft.entries.get(key) ?? null) === e.entry) map.set(key, e.error);
    return map;
  }, [savedErrors, draft.entries]);
  // The selection is a subset of the view: comparing sizes is enough.
  const allChecked: boolean | 'mixed' = checkedAll.length === 0 ? false : checkedAll.length === filtered.length ? true : 'mixed';
  const stats = useMemo(() => amountStats(checkedAll.length > 0 ? checkedAll.map((k) => rowByKey.get(k)!) : filtered, fmt), [checkedAll, rowByKey, filtered, fmt]);

  // ── Tools: what they compute ──────────────────────────────────────────────
  const [toolDialog, setToolDialog] = useState<ToolDialog>(null);
  const [dupOptions, setDupOptions] = useState<DupOptions>(DEFAULT_DUP_OPTIONS);
  const [dupOpen, setDupOpen] = useState<string | null>(null);
  // Dismissed duplicate groups and checkpoints: memory only, kept for the way back, gone at logout.
  const [toolMemory, setToolMemory] = useState<ToolMemory>(() => readTools(userId, hid));
  const rememberTools = (next: ToolMemory) => {
    setToolMemory(next);
    writeTools(userId, hid, next);
  };
  const dupGroups = useMemo(
    () => (toolView.kind === 'dup' ? findDuplicates(rows, dupOptions, { timezone, myMemberId }, toolMemory.dismissed) : []),
    [toolView.kind, rows, dupOptions, timezone, myMemberId, toolMemory.dismissed],
  );
  const recCheckpoints = (recAccountId !== null ? toolMemory.checkpoints.get(recAccountId) : undefined) ?? NO_CHECKPOINTS;
  const recChecks = useMemo(() => (rec ? checkCheckpoints(rec, rows, recCheckpoints) : null), [rec, rows, recCheckpoints]);
  const checkpointMarks = useMemo(
    () => (recChecks ? new Map<RowKey, CheckpointMark>(recChecks.results.map((r) => [r.key, { bank: r.bank, diff: r.diff }])) : null),
    [recChecks],
  );
  const confirmNotice = useMemo(() => confirmRequests(draft, { myMemberId, account: lookups.account, member: lookups.member }), [draft, myMemberId, lookups.account, lookups.member]);
  const confirmText = confirmNoticeText(t, confirmNotice);
  const names = useMemo(() => createNameIndex(lookups.accounts, lookups.categories, lookups.members), [lookups.accounts, lookups.categories, lookups.members]);
  const prefillCtx = useMemo<NewRowPrefillContext>(() => ({ timezone, now: () => new Date(), myMemberId, accounts: lookups.accounts, member: lookups.member }), [timezone, myMemberId, lookups.accounts, lookups.member]);
  const words = useMemo<LocaleWords>(
    () => ({
      columns: Object.fromEntries(IMPORT_FIELDS.map((f) => [f, [t(`expert.col.${f}`)]])),
      types: Object.fromEntries(NEW_TYPES.map((type) => [type, [t(`tx.type.${type}`), t(`expert.typeShort.${type}`)]])),
    }),
    [t],
  );
  const importChoices = useMemo<ImportChoices>(() => {
    const byKind = (kind: 'expense' | 'income') =>
      categoryTree(lookups.categories, (c) => !c.archived && c.systemKey !== 'secret' && c.kind === kind).map((c) => ({
        value: c.id,
        label: c.name,
        depth: c.parentId !== null ? 1 : 0,
        hint: c.parentId !== null ? lookups.category(c.parentId)?.name : undefined,
      }));
    const expense = byKind('expense');
    const income = byKind('income');
    return {
      accounts: lookups.accounts.filter((a) => !a.archived).map((a) => ({ value: a.id, label: accountLabel(a.id, lookups), hint: a.currency })),
      members: lookups.members.map((m) => ({ value: m.id, label: m.displayName })),
      categories: (kind) => (kind === 'expense' ? expense : income),
    };
  }, [lookups]);

  /**
   * While a save is on its way the draft holds still — every path that changes it comes through
   * `apply` or `applyTold`, and both refuse here: what the batch settles must be what it sent.
   */
  const held = (): boolean => {
    if (!inFlight.current) return false;
    show(t('expert.save.hold'));
    return true;
  };
  const HELD: Built = { proposal: null, applied: 0, skipped: {} };
  const apply = (built: Built): Built => {
    if (held()) return HELD;
    if (built.proposal) dispatch({ type: 'apply', proposal: built.proposal });
    return built;
  };
  const reasonText = (reason: SkipReason) => t(`expert.err.${reason}`, { max: MAX_NOTE });
  const firstSkip = (built: Built): SkipReason | null => (Object.keys(built.skipped)[0] as SkipReason | undefined) ?? null;
  const skippedText = (built: Built): string => {
    const skip = firstSkip(built);
    const n = Object.values(built.skipped).reduce((sum, c) => sum + (c ?? 0), 0);
    return skip && n > 0 ? `${t('expert.bulk.skipped', { count: n })} ${reasonText(skip)}` : '';
  };
  const summaryText = (s: Summary): string =>
    (['edited', 'added', 'deleted', 'restored', 'removedNew', 'reverted'] as const)
      .filter((k) => s[k] > 0)
      .map((k) => t(`expert.multi.${k}`, { count: s[k] }))
      .join(' ');

  // A gesture that may change several rows at once (bulk panel, fill-down and paste onto a selection,
  // Delete on a selection, the tools, "Hammasini bekor qilish") goes through `applyTold`: it says
  // what changed — the counts, or the gesture's own sentence — and offers Undo of exactly that step.
  // Typing into a cell never does: it changes the focused row only (see table/editors.tsx).
  const stepSeq = useRef(0);
  const undoStep = (id: number) => {
    if (inFlight.current) return;
    // Something else was done after it: a blind undo would take back that instead.
    if (topUndoId(draftRef.current) !== id) return show(t('expert.undo.stale'));
    dispatch({ type: 'undo', id });
  };
  const applyTold = (built: Built, text?: string): Built => {
    if (held()) return HELD;
    const skipped = skippedText(built);
    if (!built.proposal) {
      if (skipped) show(skipped, 'error');
      return built;
    }
    const summary = summarize(draft, built.proposal);
    const changed = Object.values(summary).some((n) => n > 0);
    const id = ++stepSeq.current;
    dispatch({ type: 'apply', proposal: { ...built.proposal, id } });
    const said = [text ?? (changed ? summaryText(summary) : t('expert.bulk.nothing')), skipped].filter(Boolean).join(' ');
    show(said, skipped ? 'error' : 'success', changed ? { label: t('expert.undo'), run: () => undoStep(id) } : undefined);
    return built;
  };

  const focusGrid = () => gridEl.current?.focus({ preventScroll: true });

  const onCursor = (next: Cursor, mode: SelectMode) => {
    setCursor(next);
    if (isLineKey(next.key)) return setAnchor(next.key);
    if (mode === 'move') return setAnchor(next.key);
    if (mode === 'toggle') {
      setAnchor(next.key);
      setChecked((prev) => {
        const set = new Set(prev);
        if (set.has(next.key)) set.delete(next.key);
        else set.add(next.key);
        return set;
      });
      return;
    }
    const from = anchor ?? cursor?.key ?? next.key;
    if (!anchor) setAnchor(from);
    setChecked(new Set(rangeKeys(items, itemIndex, from, next.key)));
  };

  const onToggleCheck = (key: RowKey, range: boolean) => {
    if (range && anchor && !isLineKey(anchor)) {
      const keys = rangeKeys(items, itemIndex, anchor, key);
      setChecked((prev) => new Set([...prev, ...keys]));
    } else {
      setChecked((prev) => {
        const set = new Set(prev);
        if (set.has(key)) set.delete(key);
        else set.add(key);
        return set;
      });
      setAnchor(key);
    }
    setCursor((c) => ({ key, col: c?.col ?? 'select' }));
  };

  const toggleAll = () => setChecked(allChecked === true ? NO_KEYS : new Set(filtered.map((r) => r.key)));

  /** A group header's checkbox: all its rows (collapsed ones too), or none when all were checked. */
  const checkGroup = (keys: readonly RowKey[]) =>
    setChecked((prev) => {
      const set = new Set(prev);
      const all = keys.every((k) => set.has(k));
      for (const k of keys) {
        if (all) set.delete(k);
        else set.add(k);
      }
      return set;
    });

  const toggleGroup = (groupKey: string) =>
    setCollapsed((prev) => {
      const set = new Set(prev);
      if (set.has(groupKey)) set.delete(groupKey);
      else set.add(groupKey);
      return set;
    });

  const startEdit = (seed: string | null) => {
    if (!cursor || saving) return;
    if (isGroupKey(cursor.key)) return toggleGroup(cursor.key.slice(2));
    if (isCheckpointKey(cursor.key)) return pickCheckpoint(Number(cursor.key.slice(2)));
    const row = rowByKey.get(cursor.key);
    if (!row) return;
    if (cursor.col === 'select') return onToggleCheck(row.key, false);
    // A new row's type cycles: expense → income → transfer.
    if (cursor.col === 'type' && row.isNew) {
      const next = NEW_TYPES[(NEW_TYPES.indexOf(row.tx.type as NewType) + 1) % NEW_TYPES.length]!;
      apply(buildSetType(draft, row.key, next));
      return;
    }
    const field = COLUMN[cursor.col].field;
    if (!field) return;
    if (row.deleted || row.cascade) return show(t('expert.err.deleted'));
    if (!canEdit(row.tx, field, myMemberId)) {
      const reason = readOnlyReason(row.tx, field, myMemberId);
      return show(reason ? t(`expert.readonly.${reason}`) : t('expert.readOnlyHere'));
    }
    setEditing({ key: row.key, col: cursor.col, seed });
  };

  const moveAfter = (move: Move) => {
    if (move === 'none' || !cursor) return;
    const [dRow, dCol] = MOVES[move];
    const next = moveCursor(items, itemIndex, columns, cursor, dRow, dCol);
    if (next) onCursor(next, 'move');
  };

  const commitCell = (key: RowKey, field: EditField, value: FieldValue, move: Move): string | null => {
    if (inFlight.current) return t('expert.save.hold');
    const built = buildSet(draft, [key], field, value, rulesCtx);
    const skip = firstSkip(built);
    if (skip) return reasonText(skip);
    applyOne(built);
    setEditing(null);
    moveAfter(move);
    return null;
  };

  /** One row edited by hand; a new row moved to another currency lost its amount — said, with Undo. */
  const applyOne = (built: Built): Built =>
    built.cleared ? applyTold(built, t('expert.newRow.amountCleared')) : built.clearedReceived ? applyTold(built, t('expert.newRow.toAmountCleared')) : apply(built);
  /** Taking back one row's change: a split or merge goes whole — said, with Undo. */
  const applyBack = (built: Built): Built => (built.together ? applyTold(built, t('expert.bundle.together', { count: built.together })) : apply(built));

  const cancelEdit = (reason: 'escape' | 'blur', error?: string) => {
    setEditing(null);
    if (reason === 'blur' && error) show(error, 'error');
  };

  const fillDown = () => {
    if (!cursor || isLineKey(cursor.key) || saving) return;
    const field = COLUMN[cursor.col].field;
    if (!field) return;
    // Checked rows: the first one's value goes to the others — a selection gesture, told with Undo.
    if (checkedKeys.length >= 2) return void applyTold(buildFill(draft, checkedKeys[0]!, checkedKeys.slice(1), field, rulesCtx));
    // Otherwise the focused row takes the value of the row above it: one row.
    const at = itemIndex.get(cursor.key) ?? 0;
    let above = at - 1;
    while (above >= 0 && items[above]!.kind !== 'row') above--;
    const source = items[above];
    if (!source || source.kind !== 'row') return;
    const built = apply(buildFill(draft, source.row.key, [cursor.key], field, rulesCtx));
    const skipped = skippedText(built);
    if (skipped) show(skipped, 'error');
  };

  const targets = (): RowKey[] => (checkedAll.length > 0 ? checkedAll : cursorRow ? [cursorRow.key] : []);

  const toggleDelete = (keys: RowKey[]) => {
    if (keys.length === 0 || saving) return;
    const built = buildToggleDelete(draft, keys, rulesCtx);
    // One saved row: its status cell says it. Several, or a new row that simply goes away: told, with Undo.
    const summary = summarize(draft, built.proposal);
    if (keys.length >= 2 || summary.removedNew > 0) return void applyTold(built);
    apply(built);
    if (built.skipped.sealed) show(t('expert.readonly.sealed'), 'error');
    if (built.skipped.bundled) show(t('expert.err.bundled'), 'error');
  };

  const copy = async () => {
    const keys = checkedKeys.length > 0 ? checkedKeys : cursorRow ? [cursorRow.key] : [];
    if (keys.length === 0) return;
    const cols = columns.map((c) => c.def.id).filter((id) => id !== 'select' && id !== 'status' && id !== 'mark');
    const header = cols.flatMap((id) => (id === 'amount' ? [tsvText(t('expert.col.amount')), tsvText(t('expert.col.currency'))] : [tsvText(t(`expert.col.${id}`))]));
    const lines = keys.map((key) => {
      const row = rowByKey.get(key)!;
      return cols.flatMap((id) => (id === 'amount' ? [cellTsv(id, row.tx, fmt), tsvText(row.tx.currency)] : [cellTsv(id, row.tx, fmt, row.isNew)]));
    });
    try {
      await navigator.clipboard.writeText(toTsv([header, ...lines]));
      show(t('expert.copied', { count: keys.length }), 'success');
    } catch {
      show(t('expert.copyFailed'), 'error');
    }
  };

  const onCommand = (command: GridCommand) => {
    switch (command.type) {
      case 'edit':
        return startEdit(null);
      case 'type':
        return startEdit(command.char);
      case 'toggleSelect':
        if (!cursor) return;
        if (isGroupKey(cursor.key)) return toggleGroup(cursor.key.slice(2));
        if (isCheckpointKey(cursor.key)) return pickCheckpoint(Number(cursor.key.slice(2)));
        return onToggleCheck(cursor.key, false);
      case 'selectAll':
        return setChecked(new Set(filtered.map((r) => r.key)));
      case 'delete':
        return toggleDelete(targets());
      case 'fillDown':
        return fillDown();
      case 'copy':
        return void copy();
      case 'newRow':
        return addRow();
      case 'escape':
        if (checked.size > 0) setChecked(NO_KEYS);
        return;
    }
  };

  // The grid's rows are memoised: they get the same handlers on every render (each runs the latest
  // one), so a cursor move or one edit redraws the rows it touched, not every row on screen.
  const gridOnCursor = useStable(onCursor);
  const gridOnCommand = useStable(onCommand);
  const gridOnToggleCheck = useStable(onToggleCheck);
  const gridOnCommit = useStable(commitCell);
  const gridOnCancelEdit = useStable(cancelEdit);
  const gridOnMoveAfter = useStable(moveAfter);

  // ── Save ──────────────────────────────────────────────────────────────────
  /** Why the draft cannot be sent as it is; `lead` goes before it (see `leadOf`). */
  const refuse = (refused: Refused, state: DraftState, only: boolean, lead = ''): false => {
    switch (refused.reason) {
      case 'empty':
        show(t(only ? 'expert.save.emptyPart' : 'expert.save.empty'));
        break;
      case 'conflicts':
        show(lead + t('expert.save.conflicts', { count: refused.count }), 'error');
        openPanel('changes');
        break;
      case 'incomplete':
        setSavedErrors(new Map([[refused.key, { error: { key: refused.key, field: refused.field, message: `expert.fill.${refused.field}` }, entry: state.entries.get(refused.key) ?? null }]]));
        jumpTo(refused.key, FIELD_COLUMN[refused.field]);
        show(lead + t('expert.save.incomplete', { count: refused.count }), 'error');
        break;
      case 'too_many':
        // Only a split or merge larger than a batch gets here: it cannot be cut.
        show(lead + t('expert.save.tooMany', { max: MAX_OPS, count: refused.count }), 'error');
        openPanel('changes');
        break;
      case 'too_large':
        show(lead + t('expert.save.tooLarge', { size: (refused.bytes / 1048576).toFixed(1) }), 'error');
        openPanel('changes');
        break;
    }
    return false;
  };

  /**
   * Saves the draft, or some of its rows (`only`, with what must come along). A save that deletes
   * anything or has CONFIRM_OPS operations first asks (counts per kind): `confirmed` is that yes, and
   * `then` runs after the confirmed save (leaving, changing the period). More than one batch takes
   * goes in parts, one after another, on the same yes (`sendParts`).
   */
  const save = async (only?: readonly RowKey[], confirmed = false, then?: (ok: boolean) => void): Promise<SaveOutcome> => {
    // A ref, not the state: two Ctrl+S in one frame must not send the batch twice.
    if (inFlight.current) return false;
    const state = draftRef.current;
    const compiled = compileOps(state, rulesCtx, only);
    if (!compiled.ok && compiled.reason !== 'too_many') return refuse(compiled, state, !!only);
    const parts = compiled.ok ? null : splitParts(state, compiled.order);
    if (!confirmed) {
      const counts = compiled.ok ? opCounts(compiled.operations) : compiled.counts;
      // Reconciled rows it changes, and rows it puts into a reconciled period: said before, not refused.
      const part = only ? closure(state, only) : undefined;
      const impact = markImpact(rows, markCtx, part);
      if (needsConfirm(counts) || impact.losing + impact.entering > 0) {
        const notice = confirmRequests(state, { myMemberId, account: lookups.account, member: lookups.member }, part);
        setEditing(null);
        setDialog({ kind: 'save', only, counts, parts: parts?.length ?? 1, notice: confirmNoticeText(t, notice), impact, then });
        return 'asked';
      }
    }
    inFlight.current = true;
    setSaving(true);
    setEditing(null);
    setSavedErrors(new Map());
    // The whole save — the batch and, if it did not come back written, the look at the rows — is one
    // tracked step: a workbench opened meanwhile (Back and forth) waits for it.
    const running = compiled.ok ? send(compiled, state, !!only).then((r) => r === true) : sendParts(parts!, compiled.count, !!only);
    trackSave(userId, hid, running);
    try {
      return await running;
    } finally {
      inFlight.current = false;
      setSaving(false);
      setSaveProgress(null);
    }
  };

  /** A later part was not written: the message starts with what the earlier ones did (`notes`: what their reloads did). */
  const leadOf = (run: PartRun | undefined, notes: readonly string[]) =>
    run && run.done > 0 ? [...notes, t('expert.save.partStop', { done: run.done, left: run.total - run.done }), ''].join(' ') : '';

  /** More than one batch takes: part after part (data/saveParts); the list is refreshed once, at the end. */
  const sendParts = async (parts: RowKey[][], total: number, only: boolean): Promise<boolean> => {
    const notes: string[] = [];
    const result = await saveParts({
      parts,
      total,
      alive: () => alive.current,
      compile: (part) => compileOps(draftRef.current, rulesCtx, part),
      send: (compiled, run) => send(compiled, draftRef.current, only, run, notes),
      split: (keys, max) => splitParts(draftRef.current, keys, max),
      onProgress: setSaveProgress,
    });
    if (result.done > 0) void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
    if (result.end === 'refused') return refuse(result.refused, draftRef.current, only, leadOf(result.run, notes));
    if (result.end !== 'written') return false;
    show([t(only ? 'expert.savedPart' : 'expert.saved', { count: result.done, left: draftRef.current.entries.size }), ...notes].join(' '), 'success');
    return true;
  };

  /**
   * One batch. `run`: it is a part of a save in parts, which says "saved" itself, once, at the end (a
   * screen that is gone cannot: then the part says its own); 'busy' asks for smaller parts, and what a
   * reload did to the rest of the draft goes to `notes`.
   */
  const send = async (compiled: Compiled, state: DraftState, only: boolean, run?: PartRun, notes: string[] = []): Promise<boolean | 'busy'> => {
    const count = compiled.operations.length;
    // The draft as the next part must find it: rendered, not only dispatched.
    const settle = (action: DraftAction, text: string) =>
      flushSync(() => settleDraft(userId, hid, action, run && alive.current ? undefined : { text, tone: 'success' }));
    const post = async (): Promise<TransactionBatchResult> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/transactions/batch', { params: { path: { householdId: hid } }, body: { operations: compiled.operations } }));
    const outcome = await sendBatch(post);
    if (outcome.ok) {
      // Each result is the row as the whole batch left it; null — deleted, or gone with its transfer.
      const written: Transaction[] = [];
      const removed: number[] = [];
      for (const r of outcome.result.results) {
        if (r.transaction) written.push(r.transaction);
        else removed.push(r.id);
      }
      // Exactly the rows sent leave the draft (never "all": nothing else may go with them).
      const text = t(only || run?.more ? 'expert.savedPart' : 'expert.saved', { count: (run?.done ?? 0) + count, left: state.entries.size - compiled.sent.length });
      settle({ type: 'saved', written, removed, keys: compiled.sent }, text);
      if (only) setChecked(NO_KEYS);
      if (!run) void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
      return true;
    }
    // An account, category or member that a row points at was archived or removed meanwhile: fresh
    // lookups, so the pickers stop offering it (the draft keeps the value; its cell is marked).
    if (refersToGone(outcome.error)) {
      void queryClient.invalidateQueries({ queryKey: ledgerKeys.accounts(hid) });
      void queryClient.invalidateQueries({ queryKey: ledgerKeys.categories(hid) });
      void queryClient.invalidateQueries({ queryKey: queryKeys.household(hid) });
    }
    const failure = classifySaveError(outcome.error, compiled.keys, (key) => effectiveOf(state, key, newCtx));
    // Refused because rows changed meanwhile, or an attempt got no answer (it may have been written
    // after all): only the rows as they are now tell what is true.
    let tail = '';
    const lead = leadOf(run, notes);
    if (outcome.retried || failure.kind === 'stale') {
      const settled = await settleAfter(compiled, state, outcome.retried, lead, settle);
      const say = (text: string) => show([lead + text, settled.tail].filter(Boolean).join(' '), 'error');
      switch (settled.kind) {
        case 'saved':
          if (settled.tail) notes.push(settled.tail);
          if (only) setChecked(NO_KEYS);
          if (!run) void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
          return true;
        case 'told':
          return false;
        case 'unreachable':
          say(t(outcome.retried ? 'expert.save.offline' : 'expert.save.stale'));
          return false;
        case 'unknown':
          say(t('expert.save.unknown'));
          return false;
        case 'pending':
          // Nothing of the batch is in place: the answer that came back is the whole story.
          tail = settled.tail;
          break;
      }
    }
    const say = (text: string) => show([lead + text, tail].filter(Boolean).join(' '), 'error');
    switch (failure.kind) {
      case 'stale':
        say(t('expert.save.stale'));
        openPanel('changes');
        return false;
      case 'row': {
        const { key } = failure.error;
        setSavedErrors(new Map([[key, { error: failure.error, entry: state.entries.get(key) ?? null }]]));
        jumpTo(key, failure.error.field ? FIELD_COLUMN[failure.error.field] : 'amount');
        openPanel('selection');
        say(t('expert.save.rowError'));
        return false;
      }
      case 'general':
        say(t(failure.message));
        return false;
      case 'network':
        // Retried, looked at, and nothing of it is in place.
        say(t(outcome.retried ? 'expert.save.notSent' : 'expert.save.offline'));
        return false;
      case 'busy':
        // Nothing was written. A large batch may simply not fit the server's time right now.
        if (run?.cut && count >= LARGE_BATCH && !tail) return 'busy';
        say(count >= LARGE_BATCH ? t('expert.save.busyLarge', { count }) : t('expert.save.busy'));
        if (count >= LARGE_BATCH) openPanel('changes');
        return false;
    }
  };

  /** One row by id, outside the period's list: found, gone (404), or not known. */
  const lookUp = async (id: number): Promise<RowNow> => {
    try {
      const { data: tx, response } = await client.GET('/api/v1/households/{householdId}/transactions/{transactionId}', {
        params: { path: { householdId: hid, transactionId: id } },
      });
      if (tx) return { tx, listed: false };
      return response.status === 404 ? 'gone' : 'unknown';
    } catch {
      return 'unknown';
    }
  };

  /**
   * After a batch that did not come back written: reload, look at every row it changed, and act on
   * what is true. `saved` — an answer was lost but every change is in place as sent (the draft
   * settles, "saved" is said); `told` — the user was told exactly what could not be applied and why;
   * `unreachable` — the list could not be reloaded; `unknown` — only creates, nothing to look at
   * (sending them again never writes twice); `pending` — nothing of the batch is in place and
   * nothing changed under it. `tail`: what the reload did to the rest of the draft, to be said with
   * the message (the reload itself stays quiet, so nothing is dropped untold).
   */
  const settleAfter = async (
    compiled: Compiled,
    state: DraftState,
    retried: boolean,
    lead: string,
    settle: (action: DraftAction, text: string) => void,
  ): Promise<Settled> => {
    const before = data.data;
    const seq = (draftRef.current.rebase?.seq ?? 0) + 1;
    setQuietThrough(seq);
    const fresh = await data.refetch();
    // No new rows, no rebase: the next one must not be silenced.
    if (fresh.isError || !fresh.data || fresh.data === before) setQuietThrough(seq - 1);
    if (fresh.isError || !fresh.data) return { kind: 'unreachable', tail: '' };
    const listed = new Map(fresh.data.map((tx) => [tx.id, tx] as const));
    const ids = unlisted(compiled.operations, listed).slice(0, LOOKUP_MAX);
    const looked = new Map(await Promise.all(ids.map(async (id) => [id, await lookUp(id)] as const)));
    const rowNow = (id: number): RowNow => {
      const tx = listed.get(id);
      return tx ? { tx, listed: true } : (looked.get(id) ?? 'unknown');
    };
    const check = checkBatch(compiled.operations, rowNow);

    // What the reload does to the draft: changes of rows no longer listed leave it (unless they are
    // in place — a date moved out of the period by this very batch), rows changed under it conflict.
    const after = draftReducer(state, { type: 'server', rows: fresh.data });
    const applied = retried && check.applied;
    let lost = 0;
    for (const entry of state.entries.values()) {
      if (entry.kind !== 'server' || listed.has(entry.id)) continue;
      if (applied && compiled.sent.includes(serverKey(entry.id))) continue;
      if (check.fates.get(entry.id) !== 'asSent') lost++;
    }
    const conflicts = after.rebase?.conflicts ?? 0;
    const tail = [lost > 0 ? t('expert.save.lost', { count: lost }) : '', conflicts > 0 ? t('expert.save.marked', { count: conflicts }) : ''].filter(Boolean).join(' ');

    if (applied) {
      const written: Transaction[] = [];
      const removed: number[] = [];
      for (const op of compiled.operations) {
        if (op.op === 'delete') removed.push(op.id);
        else if (op.op === 'update') {
          const now = rowNow(op.id);
          if (typeof now === 'object') written.push(now.tx);
        }
      }
      const text = [t('expert.saved.checked'), tail].filter(Boolean).join(' ');
      settle({ type: 'saved', written, removed, keys: compiled.sent }, text);
      return { kind: 'saved', tail };
    }
    if (check.checked === 0) return { kind: retried ? 'unknown' : 'pending', tail };
    if (check.counts.pending === check.checked) return { kind: 'pending', tail };

    const c = check.counts;
    const why = (['deleted', 'moved', 'unknown', 'changed', 'asSent'] as const).filter((f) => c[f] > 0).map((f) => t(`expert.save.why.${f}`, { count: c[f] }));
    const rest = [...after.entries.values()].some((e) => !isConflict(e, after.server));
    const text = [`${lead}${t(retried ? 'expert.save.notConfirmed' : 'expert.save.notApplied')} ${why.join('; ')}.`, tail, rest ? t('expert.save.again') : '']
      .filter(Boolean)
      .join(' ');
    show(text, 'error');
    // The first row now in conflict gets the cursor (its inspector offers "keep mine" / "theirs").
    const clash = [...after.entries].find(([, e]) => isConflict(e, after.server))?.[0];
    if (clash) setCursor({ key: clash, col: cursor?.col ?? 'date' });
    openPanel('changes');
    return { kind: 'told', tail };
  };

  /** "Keyingi qism": selects the next rows of the draft that fit one batch. */
  const selectNextPart = () => {
    const order = touched.filter((r) => !r.conflict).map((r) => r.key);
    const part = nextPart(draft, order);
    setChecked(new Set(part));
    if (part[0]) jumpTo(part[0]);
  };

  // ── Panels and layout ─────────────────────────────────────────────────────
  // Compact: the rail is a strip, opened as a drawer for the moment only (not remembered).
  const [railDrawer, setRailDrawer] = useState(false);
  const railOpen = compact ? railDrawer : isRailOpen(prefs, tier);
  const panelOpen = isPanelOpen(prefs, tier);
  const setRailOpen = (open: boolean) => (compact ? setRailDrawer(open) : patchPrefs({ railOpen: { ...prefs.railOpen, [tier]: open } }));
  const setPanelOpen = (open: boolean) => patchPrefs({ panelOpen: { ...prefs.panelOpen, [tier]: open } });
  function openPanel(tab: PanelTab) {
    setPrefs((p) => ({ ...p, panelTab: p.panelSplit && tier === 'wide' && p.panelTab2 === tab ? p.panelTab : tab, panelOpen: { ...p.panelOpen, [tier]: true } }));
  }

  function jumpTo(key: RowKey, col: ColumnId = cursor?.col ?? 'date') {
    if (!itemIndex.has(key)) {
      setFilters(EMPTY_FILTERS);
      setCollapsed(new Set());
    }
    setCursor({ key, col: col === 'select' || col === 'status' ? 'date' : col });
    setAnchor(key);
    focusGrid();
  }

  /** Shows `next`; a preset chosen by name is remembered (only that: a custom range or a step is not). */
  const takePeriod = (next: Period, preset: PresetId | null) => {
    setPeriod(next);
    if (preset) patchPrefs({ periodPreset: preset });
  };
  const changePeriod = (next: Period, preset: PresetId | null = null) => {
    if (samePeriod(next, period)) return takePeriod(period, preset);
    if (dirty) return setDialog({ kind: 'period', next, preset });
    takePeriod(next, preset);
  };

  const leave = (how: 'keep' | 'drop') => {
    leaving.current = how;
    setDialog(null);
    const idx = (window.history.state as { idx?: number } | null)?.idx ?? 0;
    if (idx > 0) void navigate(-1);
    else void navigate('/history');
  };

  // ── Keyboard: the whole screen ────────────────────────────────────────────
  const globalHandlers = useRef<Record<GlobalAction | 'saveNow', () => void>>({
    undo() {},
    redo() {},
    save() {},
    saveNow() {},
    search() {},
    help() {},
    periodPrev() {},
    periodNext() {},
    periodPick() {},
  });
  useLayoutEffect(() => {
    globalHandlers.current = {
      undo: () => !held() && dispatch({ type: 'undo' }),
      redo: () => !held() && dispatch({ type: 'redo' }),
      save: () => {
        // Whatever field has the focus — a cell editor, the inspector, the bulk panel — commits into
        // the draft first (they all commit on blur); the save then runs with this render's state.
        const active = document.activeElement;
        if (active instanceof HTMLElement && active !== searchEl.current && active.matches(EDITABLE)) active.blur();
        setTimeout(() => globalHandlers.current.saveNow(), 0);
      },
      saveNow: () => void save(),
      search: () => {
        searchEl.current?.focus();
        searchEl.current?.select();
      },
      help: () => setDialog({ kind: 'help' }),
      periodPrev: () => changePeriod(stepPeriod(period, -1)),
      periodNext: () => canStepForward(period, today) && changePeriod(stepPeriod(period, 1)),
      periodPick: () => setPeriodOpen(true),
    };
  });
  const dialogOpen = dialog !== null;
  // In the capture phase: a cell editor or a picker that keeps its keys to itself (Enter, arrows…)
  // must not swallow Ctrl+S or Ctrl+F. The browser's own Ctrl+S ("save page") never runs here — inside
  // a dialog Ctrl+S does nothing at all (a save that asks first is confirmed with Enter, never by
  // pressing Ctrl+S again).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target instanceof HTMLElement ? e.target : null;
      const inDialog = dialogOpen || !!target?.closest('[role="dialog"]');
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.code === 'KeyS') e.preventDefault();
      if (inDialog) return;
      const typing = !!target?.matches(EDITABLE);
      const action = globalAction(e, typing);
      if (!action) return;
      e.preventDefault();
      globalHandlers.current[action]();
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [dialogOpen]);

  // The grid gets the keyboard as soon as there is something in it.
  const ready = !!data.data && !lookups.isPending;
  useEffect(() => {
    if (ready) focusGrid();
  }, [ready]);

  // ── Choices for editors ───────────────────────────────────────────────────
  const choicesFor = useCallback(
    (row: GridRow, field: EditField): ChoiceItem[] => {
      if (field === 'category') {
        return categoryChoices(row.tx, row.saved, rulesCtx, lookups.categories).map((c) => ({
          value: c.id,
          label: c.name,
          depth: c.parentId !== null ? 1 : 0,
          hint: c.parentId !== null ? lookups.category(c.parentId)?.name : undefined,
        }));
      }
      if (field === 'account' || field === 'toAccount') {
        return accountChoices(row.tx, row.saved, field, lookups.accounts).map((a) => ({ value: a.id, label: accountLabel(a.id, lookups), hint: a.currency }));
      }
      if (field === 'member') {
        const list = lookups.members.map((m) => ({ value: m.id, label: m.displayName }));
        const saved = row.saved?.memberId;
        if (saved && !list.some((m) => m.value === saved)) list.push({ value: saved, label: '…' });
        return list;
      }
      return [];
    },
    [rulesCtx, lookups],
  );
  const bulkChoices = useMemo(() => {
    const kind = (k: 'expense' | 'income') => t(k === 'expense' ? 'tx.type.expense' : 'tx.type.income');
    return {
      categories: categoryTree(lookups.categories, (c) => !c.archived && c.systemKey !== 'secret').map((c) => ({
        value: c.id,
        label: c.name,
        depth: c.parentId !== null ? 1 : 0,
        hint: c.parentId === null ? kind(c.kind) : lookups.category(c.parentId)?.name,
      })),
      accounts: lookups.accounts.filter((a) => !a.archived).map((a) => ({ value: a.id, label: accountLabel(a.id, lookups), hint: a.currency })),
      members: lookups.members.map((m) => ({ value: m.id, label: m.displayName })),
    };
  }, [lookups, t]);

  /** A bulk-panel step on the checked rows, built but not applied (the panel previews it). */
  const buildBulk = (action: BulkAction): Built => {
    const keys = checkedAll;
    let built: Built;
    switch (action.kind) {
      case 'category':
      case 'account':
      case 'member':
        built = buildSet(draft, keys, action.kind, action.value, rulesCtx);
        break;
      case 'date':
        built = buildSet(draft, keys, 'date', action.day, rulesCtx);
        break;
      case 'shift':
        built = buildShiftDays(draft, keys, action.days, rulesCtx);
        break;
      case 'note':
        built = buildNote(draft, keys, action.mode, action.text, action.find, rulesCtx);
        break;
      case 'delete':
        built = buildToggleDelete(draft, keys, rulesCtx);
        break;
      case 'revert':
        built = buildRevert(draft, keys);
        break;
    }
    return built;
  };
  const runBulk = (action: BulkAction): Built => applyTold(buildBulk(action));

  const setOne = (row: GridRow, field: EditField, value: FieldValue): string | null => {
    const built = buildSet(draft, [row.key], field, value, rulesCtx);
    const skip = firstSkip(built);
    if (skip) return reasonText(skip);
    applyOne(built);
    return null;
  };

  // ── Tools: actions ────────────────────────────────────────────────────────
  /** Puts the cursor on a row that is about to appear (no filter clearing, unlike jumpTo). */
  const landOn = (key: RowKey, col: ColumnId) => {
    setCursor({ key, col });
    setAnchor(key);
    focusGrid();
  };

  /** "Yangi qator": an expense prefilled from the focused row; the amount opens for typing. */
  function addRow() {
    if (saving) return;
    let values: NewValues = newRowValues(cursorRow?.tx ?? null, prefillCtx);
    const recAccount = recAccountId !== null ? lookups.account(recAccountId) : undefined;
    if (recAccount && !recAccount.archived) values = { ...values, accountId: recAccount.id };
    const clientId = uuid();
    apply(buildAdd(draft, values, clientId));
    const key = newKey(clientId);
    setFilters((f) => (f.pinned ? { ...f, pinned: null } : f));
    setChecked(NO_KEYS);
    landOn(key, 'amount');
    setEditing({ key, col: 'amount', seed: null });
  }

  /** Ctrl+V on the grid: one cell → the focused column of the selected rows; a block → the preview. */
  const pasteText = (text: string) => {
    if (saving) return;
    const table = parseTsv(text).rows;
    if (table.length === 0) return;
    if (table.length > 1 || table[0]!.length > 1) return setToolDialog({ kind: 'import', text });
    if (!cursor || isLineKey(cursor.key)) return;
    const field = COLUMN[cursor.col].field;
    if (!field) return show(t('expert.paste.noColumn'), 'error');
    const cell = table[0]![0]!;
    const keys = checkedAll.length >= 2 ? checkedAll : [cursor.key];
    // Assigned inside the callback: the declared type keeps TypeScript from narrowing it to null.
    let failure = null as CellPasteError | null;
    const built = buildEdit(
      draft,
      keys,
      field,
      (tx) => {
        const kind = tx.type === 'income' ? 'income' : tx.type === 'expense' || tx.type === 'debt_charge' ? 'expense' : null;
        const result = pastedValue(field, cell, tx, names, kind);
        if (result.ok) return result.value;
        failure ??= result.error;
        return null;
      },
      rulesCtx,
      'paste',
    );
    const skip = firstSkip(built);
    if (built.proposal) applyTold(built, t('expert.paste.applied', { count: built.applied }));
    else if (failure) show(t('expert.paste.failed', { reason: t(`expert.paste.err.${failure}`) }), 'error');
    else if (skip) show(t('expert.paste.failed', { reason: reasonText(skip) }), 'error');
  };

  const importRows = (list: NewValues[]) => {
    const created = list.map((values) => ({ values, clientId: uuid() }));
    const built = buildAddRows(draft, created, 'paste');
    setToolDialog(null);
    if (!built.proposal) return;
    applyTold(built, t('expert.import.added', { count: created.length }));
    setFilters((f) => (f.pinned ? { ...f, pinned: null } : f));
    setChecked(new Set(created.map((c) => newKey(c.clientId))));
    landOn(newKey(created[0]!.clientId), 'date');
  };

  // Duplicates
  const pinRows = (label: string, keys: readonly RowKey[]) => {
    setFilters((f) => ({ ...f, pinned: { label, keys } }));
    if (keys[0]) landOn(keys[0], cursor?.col && cursor.col !== 'select' && cursor.col !== 'status' ? cursor.col : 'date');
  };
  const selectDupGroup = (group: DupGroup | null) => {
    setDupOpen(group?.id ?? null);
    if (group) pinRows(t('expert.dup.pinned'), group.keys);
    else setFilters((f) => ({ ...f, pinned: null }));
  };
  const stageDuplicates = (keys: readonly RowKey[]) => {
    applyTold(buildStageDelete(draft, keys, rulesCtx, 'dedupe'));
  };
  const dismissDupGroup = (group: DupGroup) => {
    rememberTools({ ...toolMemory, dismissed: new Set([...toolMemory.dismissed, group.id]) });
    if (dupOpen === group.id) selectDupGroup(null);
    show(t('expert.dup.dismissed'));
  };

  // Recurring series: the one whose rows are pinned — while the pin is still its own (another tool or
  // "Hammasini koʻrsatish" replacing the pin ends it).
  const [recurShown, setRecurShown] = useState<RecurringShow | null>(null);
  const recurShownId = recurShown && filters.pinned?.keys === recurShown.keys ? recurShown.id : null;
  const showRecurring = (series: RecurringShow | null) => {
    setRecurShown(series);
    if (series) pinRows(t('expert.recur.pinned', { title: series.title }), series.keys);
    else setFilters((f) => (f.pinned ? { ...f, pinned: null } : f));
  };
  const dismissRecurring = (id: string) => {
    rememberTools({ ...toolMemory, recurDismissed: new Set([...toolMemory.recurDismissed, id]) });
    if (recurShownId === id) showRecurring(null);
    show(t('expert.recur.dismissed'));
  };

  // Split and merge
  const splitAvailability = (() => {
    if (!subject) return { reason: t('expert.tools.split.pick') };
    const block = splitBlock(subject, myMemberId);
    return { reason: block ? t(`expert.block.${block}`) : null };
  })();
  // Over the whole selection (hundreds of rows): once per selection or draft, not once per render.
  const mergeRows = useMemo(() => checkedAll.map((k) => rowByKey.get(k)).filter((r): r is GridRow => r !== undefined), [checkedAll, rowByKey]);
  const mergeProblem = useMemo((): MergeBlock | null => (checkedAll.length >= 2 ? mergeBlock(mergeRows, myMemberId) : { reason: 'count' }), [checkedAll.length, mergeRows, myMemberId]);
  const mergeReason =
    checkedAll.length < 2
      ? t('expert.tools.merge.pick')
      : mergeProblem
        ? 'key' in mergeProblem
          ? t('expert.block.oneRow', { reason: t(`expert.block.${mergeProblem.reason}`) })
          : t(`expert.block.merge.${mergeProblem.reason}`)
        : null;
  const mergeBlockedRow = mergeProblem && 'key' in mergeProblem ? mergeProblem.key : null;
  const openSplit = () => subject && !splitAvailability.reason && setToolDialog({ kind: 'split', key: subject.key });
  const openMerge = () => mergeReason === null && setToolDialog({ kind: 'merge', keys: checkedAll });
  const runSplit = (key: RowKey, parts: SplitPart[]) => {
    const clientIds = parts.slice(1).map(() => uuid());
    const built = buildSplit(draft, key, parts, clientIds, uuid(), rulesCtx);
    setToolDialog(null);
    if (!built) return;
    applyTold(built, t('expert.split.done', { count: parts.length }));
    setChecked(new Set([key, ...clientIds.map(newKey)]));
    landOn(key, 'amount');
  };
  const runMerge = (keys: readonly RowKey[], plan: MergePlan) => {
    const list = keys.map((k) => rowByKey.get(k)).filter((r): r is GridRow => !!r);
    const keeper = mergeKeeper(list, draft);
    const built = buildMerge(draft, list, plan, uuid(), rulesCtx);
    setToolDialog(null);
    if (!built) return;
    applyTold(built, t('expert.merge.done', { count: list.length }));
    setChecked(NO_KEYS);
    landOn(keeper.key, 'amount');
  };

  // Reconciliation
  const adjust = useAdjustAccount(hid);
  const recAccount = recAccountId !== null ? lookups.account(recAccountId) : undefined;
  const reachesNow = period.to >= today;
  const adjustTarget = recAccount && rec && !rec.stale && recChecks ? adjustmentTarget(recAccount.balanceMinor, recChecks.results) : null;
  const setCheckpoints = (accountId: number, next: ReadonlyMap<RowKey, bigint>) => {
    const all = new Map(toolMemory.checkpoints);
    if (next.size > 0) all.set(accountId, next);
    else all.delete(accountId);
    rememberTools({ ...toolMemory, checkpoints: all });
  };
  const startReconcile = (accountId: number) => {
    setToolView({ kind: 'rec', accountId });
    setRecDesc(false);
    setPickedCheckpoint(null);
    setFilters((f) => (f.pinned ? { ...f, pinned: null } : f));
    setCollapsed(new Set());
  };
  const closeReconcile = () => {
    setToolView({ kind: 'home' });
    setPickedCheckpoint(null);
    setFilters((f) => (f.pinned ? { ...f, pinned: null } : f));
  };

  // Bank statement. The dialog says what each of its commands did (the toast sits under a dialog);
  // a command is refused while a save is on its way, like every other change of the draft.
  // The kept statement lives outside React (data/statementMemory): read on render, re-rendered by hand.
  const [, setStatementTick] = useState(0);
  /** The dialog went away to change the period: it comes back once that period's rows are in (or the change was cancelled). */
  const [statementResume, setStatementResume] = useState<Period | null>(null);
  if (statementResume && toolDialog === null && dialog === null && !saving) {
    const loaded = data.isError || (!!data.data && !data.isPlaceholderData && data.data === fed);
    if (!samePeriod(period, statementResume) || loaded) {
      setStatementResume(null);
      setToolDialog({ kind: 'statement' });
    }
  }
  const applyStatement = (proposal: Proposal): number | null => {
    if (inFlight.current) return null;
    const id = ++stepSeq.current;
    dispatch({ type: 'apply', proposal: { ...proposal, id } });
    return id;
  };
  const undoStatement = (id: number): boolean => {
    if (inFlight.current || topUndoId(draftRef.current) !== id) return false;
    dispatch({ type: 'undo', id });
    return true;
  };
  /** Rows the statement added: selected in the grid behind the dialog, which keeps the focus. */
  const landStatement = (keys: readonly RowKey[]) => {
    setFilters((f) => (f.pinned ? { ...f, pinned: null } : f));
    setChecked(new Set(keys));
    if (keys[0]) {
      setCursor({ key: keys[0], col: 'date' });
      setAnchor(keys[0]);
    }
  };
  const statementHost = (): StatementHost => ({
    t,
    userId,
    hid,
    timezone,
    myMemberId,
    lookups,
    accountItems: importChoices.accounts,
    categoryItems: importChoices.categories,
    accountName: (id) => accountLabel(id, lookups),
    rows,
    draft,
    rulesCtx,
    period,
    loading: !data.isError && (!data.data || data.isPlaceholderData || data.data !== fed),
    locked: saving,
    draftOps: draftCount,
    maxOps: MAX_OPS,
    initialAccount: recAccountId ?? cursorRow?.tx.accountId ?? null,
    onApply: applyStatement,
    onUndo: undoStatement,
    onLand: landStatement,
    onPin: (label, keys) => {
      setToolDialog(null);
      pinRows(label, keys);
    },
    onPeriod: (next) => {
      setToolDialog(null);
      setStatementResume(next);
      changePeriod(next);
    },
    onReconcile: (accountId) => {
      setToolDialog(null);
      startReconcile(accountId);
      openPanel('tools');
    },
    onClose: () => {
      setToolDialog(null);
      setStatementTick((n) => n + 1);
    },
  });
  const keptStatement = readStatement(userId, hid);
  const statementTool = {
    kept: keptStatement
      ? {
          file: keptStatement.doc.name || t('expert.tools.stmt.pasted'),
          rows: keptStatement.rows,
          account: accountLabel(keptStatement.doc.accountId, lookups),
          touched: keptStatement.doc.touched,
        }
      : null,
    onOpen: () => setToolDialog({ kind: 'statement' }),
    onForget: () => {
      writeStatement(userId, hid, null);
      setStatementTick((n) => n + 1);
    },
  };
  /** A checkpoint's line in the grid: its detail in the reconciliation panel. */
  function pickCheckpoint(id: number) {
    setPickedCheckpoint(id);
    openPanel('tools');
  }
  /** "Davrga oʻtish": the checkpoint's interval as the period (cut to 400 days and to today — said). */
  const gotoInterval = (from: string | null, at: string) => {
    const { period: interval, clamped } = intervalPeriod(from, at, timezone);
    const next = interval.to > today ? { from: interval.from <= today ? interval.from : today, to: today } : interval;
    if (clamped) show(t('expert.cp.clamped'), 'info');
    changePeriod(next);
  };
  /** The rows a checkpoint names, pinned (those loaded in the period). */
  const showCheckpointRows = (label: string, ids: readonly number[]) => {
    const keys = ids.map(serverKey).filter((k) => rowByKey.has(k));
    if (keys.length > 0) pinRows(label, keys);
  };
  // "Farqni toʻgʻrilash" books an absolute balance: target = current balance + the checkpoint's
  // difference. So right before asking, the rows, the balance and the statement are read again, and
  // the confirmation shows (and sends as `expectedBalanceMinor`) the balance it was computed from. If
  // the account moved before the yes reaches the server, it answers `409 balance_changed`, writes
  // nothing, and the dialog comes back with the new numbers.
  const [adjustAsk, setAdjustAsk] = useState<AdjustAsk | null>(null);
  const [adjustPrep, setAdjustPrep] = useState<{ changed: boolean; ready: boolean } | null>(null);
  const prepareAdjust = (changed: boolean) => {
    setAdjustAsk(null);
    setAdjustPrep({ changed, ready: false });
    void Promise.all([data.refetch(), queryClient.refetchQueries({ queryKey: ledgerKeys.accounts(hid), exact: true }), statementQuery.refetch()]).then(() =>
      setAdjustPrep((p) => (p ? { ...p, ready: true } : p)),
    );
  };
  // The fresh data is in once the draft has taken the refetched rows (`fed`): then the numbers are
  // computed — in render, from exactly what the screen shows.
  if (adjustPrep?.ready && data.data === fed) {
    setAdjustPrep(null);
    if (recAccount && adjustTarget !== null && draftCount === 0) setAdjustAsk({ expected: BigInt(recAccount.balanceMinor), target: adjustTarget, changed: adjustPrep.changed });
    else show(t('expert.rec.adjust.recheck'), 'error');
  }
  const runAdjust = () => {
    const ask = adjustAsk;
    if (!recAccount || !ask) return;
    setAdjustAsk(null);
    adjust.mutate(
      { id: recAccount.id, actualBalanceMinor: Number(ask.target), expectedBalanceMinor: Number(ask.expected), note: t('expert.rec.adjust.note') },
      {
        onSuccess: () => {
          // The correction books the difference after the checkpoints: they have done their job.
          setCheckpoints(recAccount.id, NO_CHECKPOINTS);
          show(t('expert.rec.adjusted'), 'success');
        },
        onError: (error) => {
          if (error instanceof ApiError && error.status === 409 && error.code === 'balance_changed') return prepareAdjust(true);
          show(t('expert.rec.adjustFailed', { reason: t(errorKey(error)) }), 'error');
        },
      },
    );
  };
  const statementState: StatementState =
    statementQuery.isError && !statementQuery.data
      ? { kind: 'error', tooLong: isOutOfRange(statementQuery.error), retry: () => void statementQuery.refetch() }
      : rec
        ? { kind: 'ready', rec }
        : { kind: 'loading' };

  const renderSplit = (key: RowKey): ReactNode => {
    const row = rowByKey.get(key);
    if (!row) return null;
    return (
      <SplitDialog
        t={t}
        row={row}
        categories={choicesFor(row, 'category')}
        members={choicesFor(row, 'member')}
        ctx={rulesCtx}
        onApply={(parts) => runSplit(key, parts)}
        onClose={() => setToolDialog(null)}
      />
    );
  };
  const renderMerge = (keys: readonly RowKey[]): ReactNode => {
    const list = keys.map((k) => rowByKey.get(k)).filter((r): r is GridRow => !!r);
    if (list.length < 2) return null;
    const keeper = mergeKeeper(list, draft);
    return (
      <MergeDialog
        t={t}
        fmt={fmt}
        today={today}
        rows={list}
        keeper={keeper}
        categories={choicesFor(keeper, 'category')}
        members={choicesFor(keeper, 'member')}
        ctx={rulesCtx}
        onApply={(plan) => runMerge(keys, plan)}
        onClose={() => setToolDialog(null)}
      />
    );
  };

  const renderTools = (): ReactNode => {
    if (toolView.kind === 'dup') {
      return (
        <DuplicatesView
          t={t}
          fmt={fmt}
          today={today}
          groups={dupGroups}
          rowByKey={rowByKey}
          options={dupOptions}
          selected={dupOpen}
          locked={saving}
          onOptions={(options) => {
            setDupOptions(options);
            selectDupGroup(null);
          }}
          onSelect={selectDupGroup}
          onKeepOne={(group, keeper) => stageDuplicates(keepOnly(group, keeper))}
          onDismiss={dismissDupGroup}
          onApplyStrong={(groups) => stageDuplicates(groups.flatMap((g) => g.removable))}
          onJump={(key) => landOn(key, 'date')}
          onBack={() => {
            selectDupGroup(null);
            setToolView({ kind: 'home' });
          }}
        />
      );
    }
    if (toolView.kind === 'recur') {
      return (
        <Suspense
          fallback={
            <p className="p-4 text-[0.8125rem] text-ink-muted" role="status">
              {t('common.loading')}
            </p>
          }
        >
          <RecurringView
            t={t}
            hid={hid}
            timezone={timezone}
            today={today}
            period={period}
            myMemberId={myMemberId}
            baseCurrency={household.baseCurrency}
            accounts={lookups.accounts}
            categories={lookups.categories}
            members={lookups.members}
            rows={rows}
            loading={lookups.isPending || (!data.isError && (!data.data || data.isPlaceholderData || data.data !== fed))}
            canCreate={current.can('utilities.manage')}
            dismissed={toolMemory.recurDismissed}
            shown={recurShownId}
            onShow={showRecurring}
            onDismiss={dismissRecurring}
            onWiden={() => changePeriod(presetPeriod('last12', today), 'last12')}
            onBack={() => setToolView({ kind: 'home' })}
          />
        </Suspense>
      );
    }
    if (toolView.kind === 'rec' && recAccount) {
      return (
        <ReconcileView
          t={t}
          fmt={fmt}
          today={today}
          hid={hid}
          periodFrom={period.from}
          periodTo={period.to}
          picked={pickedCheckpoint}
          onPick={setPickedCheckpoint}
          loaded={(id) => rowByKey.has(serverKey(id))}
          onShowRows={showCheckpointRows}
          onGoto={gotoInterval}
          onNotice={show}
          account={recAccount}
          accountLabel={accountLabel(recAccount.id, lookups)}
          state={statementState}
          results={recChecks?.results ?? []}
          first={recChecks?.first ?? null}
          rowByKey={rowByKey}
          cursorRow={cursorRow}
          reachesNow={reachesNow}
          draftEmpty={draftCount === 0}
          adjustTarget={adjustTarget}
          adjusting={adjust.isPending || adjustPrep !== null}
          ask={adjustAsk}
          onAsk={() => prepareAdjust(false)}
          onCancelAsk={() => setAdjustAsk(null)}
          onCheckpoint={(key, bank) => setCheckpoints(recAccount.id, new Map([...recCheckpoints, [key, bank]]))}
          onRemoveCheckpoint={(key) => setCheckpoints(recAccount.id, new Map([...recCheckpoints].filter(([k]) => k !== key)))}
          onNarrow={(keys) => pinRows(t('expert.rec.pinned'), keys)}
          onJump={(key) => landOn(key, 'balance')}
          onRefresh={() => {
            void data.refetch();
            void statementQuery.refetch();
          }}
          onAdjust={runAdjust}
          onClose={closeReconcile}
        />
      );
    }
    return (
      <ToolsHome
        t={t}
        locked={saving}
        mod={mod}
        onNewRow={addRow}
        onPaste={() => setToolDialog({ kind: 'import', text: null })}
        onDuplicates={() => setToolView({ kind: 'dup' })}
        onRecurring={() => setToolView({ kind: 'recur' })}
        split={splitAvailability}
        onSplit={openSplit}
        merge={{ reason: mergeReason, onShow: mergeBlockedRow ? () => landOn(mergeBlockedRow, 'date') : undefined }}
        onMerge={openMerge}
        accounts={importChoices.accounts}
        initialAccount={cursorRow?.tx.accountId ?? null}
        onReconcile={startReconcile}
        statement={statementTool}
      />
    );
  };


  const renderTab = (tab: PanelTab): ReactNode => {
    if (tab === 'tools') return renderTools();
    if (tab === 'changes') {
      return (
        <ChangesPanel
          t={t}
          rows={touched}
          counts={counts}
          errors={errors}
          fmt={fmt}
          lookups={lookups}
          today={today}
          locked={saving}
          maxOps={MAX_OPS}
          selectedTouched={checkedAll.filter((k) => draft.entries.has(k)).length}
          onJump={(key) => jumpTo(key)}
          onRevert={(key) => applyBack(buildRevert(draft, [key]))}
          onNextPart={selectNextPart}
          onSavePart={() => void save(checkedAll.filter((k) => draft.entries.has(k)))}
          confirmNotice={confirmText}
        />
      );
    }
    if (tab === 'summary') {
      return (
        <SummaryPanel
          t={t}
          hid={hid}
          bounds={bounds}
          ctx={lookups}
          hasDraft={dirty}
          onFilterCategory={(id) => setFilters((f) => ({ ...f, categories: [id] }))}
        />
      );
    }
    if (checkedAll.length >= 2) {
      const selectedRows = checkedAll.map((k) => rowByKey.get(k)!);
      return (
        <BulkEdit
          key="bulk"
          t={t}
          count={checkedAll.length}
          today={today}
          categories={bulkChoices.categories}
          accounts={bulkChoices.accounts}
          members={bulkChoices.members}
          allDeleted={selectedRows.every((r) => r.deleted || r.cascade)}
          anyChanged={selectedRows.some((r) => r.entry !== null)}
          locked={saving}
          onRun={runBulk}
          onPreview={buildBulk}
          onClear={() => setChecked(NO_KEYS)}
          mergeBlock={mergeReason}
          onMerge={openMerge}
        />
      );
    }
    if (!subject) {
      return <EmptyState icon={<MousePointerClick className="size-6" aria-hidden="true" />} title={t('expert.inspect.none')} body={t('expert.inspect.noneHint')} />;
    }
    return (
      <Inspector
        key={subject.key}
        t={t}
        row={subject}
        error={errors.get(subject.key) ?? null}
        fmt={fmt}
        lookups={lookups}
        myMemberId={myMemberId}
        today={today}
        locked={saving}
        choicesFor={choicesFor}
        onSet={(field, value) => setOne(subject, field, value)}
        onToggleDelete={() => toggleDelete([subject.key])}
        onRevert={() => applyBack(buildRevert(draft, [subject.key]))}
        onKeepTheirs={() => applyBack(buildKeepTheirs(draft, [subject.key]))}
        onReapply={() => apply(buildReapply(draft, [subject.key]))}
        onJump={(id) => jumpTo(`t${id}`)}
        onSetType={(type) => apply(buildSetType(draft, subject.key, type))}
        onSplit={splitAvailability.reason === null ? openSplit : null}
        marks={marksOf(subject)}
        checkpointAt={checkpointAtOf}
        projectedBalance={gridBalances.get(subject.key) ?? null}
        onVerifyBalance={subject.id !== null ? (accountId, verified) => verifyRowBalance(subject.id!, accountId, verified) : null}
        onReconcile={(accountId) => {
          startReconcile(accountId);
          openPanel('tools');
        }}
      />
    );
  };

  // ── Render ────────────────────────────────────────────────────────────────
  const tooMany = data.error instanceof TooManyRowsError;
  const status: Parameters<typeof TopBar>[0]['status'] =
    data.isError && data.data && !tooMany ? { kind: 'error', retry: () => void data.refetch() } : data.isFetching && data.data ? { kind: 'refreshing' } : { kind: 'idle' };

  let body: ReactNode;
  if (tooMany) {
    body = (
      <EmptyState
        icon={<CalendarX2 className="size-6" aria-hidden="true" />}
        title={t('expert.tooMany.title')}
        body={t('expert.tooMany.body', { max: MAX_ROWS.toLocaleString('ru-RU') })}
        action={
          <Btn variant="primary" onClick={() => changePeriod(presetPeriod('thisMonth', today), 'thisMonth')}>
            {t('expert.tooMany.action')}
          </Btn>
        }
      />
    );
  } else if (!data.data && data.isError) {
    body = (
      <EmptyState
        icon={<CircleAlert className="size-6" aria-hidden="true" />}
        title={t('expert.loadError')}
        action={
          <Btn variant="primary" onClick={() => void data.refetch()}>
            {t('common.retry')}
          </Btn>
        }
      />
    );
  } else if (!ready) {
    body = (
      <div className="flex h-full flex-col items-center justify-center gap-3 text-sm text-ink-muted" role="status">
        <Spinner size={24} />
        {t('expert.loading', { count: data.loaded })}
      </div>
    );
  } else {
    const empty =
      rows.length === 0 ? (
        <EmptyState icon={<CalendarX2 className="size-6" aria-hidden="true" />} title={t('expert.empty.title')} body={t('expert.empty.body')} />
      ) : (
        <EmptyState
          icon={<SearchX className="size-6" aria-hidden="true" />}
          title={t('expert.emptyFiltered.title')}
          body={t('expert.emptyFiltered.body')}
          action={<Btn onClick={() => setFilters(EMPTY_FILTERS)}>{t('expert.clearFilters')}</Btn>}
        />
      );
    body = (
      <TxGrid
        items={items}
        index={itemIndex}
        columns={columns}
        scale={scale}
        rowHeight={rowH}
        headerHeight={headH}
        compact={prefs.density === 'compact'}
        sort={prefs.sort}
        sortLock={recKeys ? { cols: ['date', 'time'], dir: recDesc ? 'desc' : 'asc', hint: t('expert.rec.sortHint'), toggleHint: t('expert.rec.sortToggle') } : null}
        cursor={cursor}
        checked={checked}
        allChecked={allChecked}
        editing={editing}
        errors={errors}
        locked={saving}
        fmt={fmt}
        arrangeCtx={arrangeCtx}
        today={today}
        myMemberId={myMemberId}
        label={t('expert.grid.label')}
        empty={empty}
        choicesFor={choicesFor}
        onCursor={gridOnCursor}
        onCommand={gridOnCommand}
        onToggleCheck={gridOnToggleCheck}
        onToggleAll={toggleAll}
        onToggleGroup={toggleGroup}
        onCheckGroup={checkGroup}
        onSort={(col: SortColumn, additive) => (recKeys ? setRecDesc((d) => !d) : patchPrefs({ sort: toggleSort(prefs.sort, col, additive) }))}
        onResize={(col, width) => setPrefs((p) => ({ ...p, columns: { ...p.columns, widths: { ...p.columns.widths, [col]: width } } }))}
        onMoveColumn={(col, before) => setPrefs((p) => ({ ...p, columns: moveColumn(p.columns, col, before) }))}
        onCommit={gridOnCommit}
        onCancelEdit={gridOnCancelEdit}
        onMoveAfterEdit={gridOnMoveAfter}
        gridRef={setGridEl}
        onPaste={pasteText}
        balances={gridBalances}
        checkpoints={checkpointMarks}
        balanceCurrency={recAccount?.currency ?? household.baseCurrency}
        marksOf={marksOf}
        onPickCheckpoint={pickCheckpoint}
        pickedCheckpoint={pickedCheckpoint}
        onMeasure={setGridWidth}
      />
    );
  }

  const progress = data.isFetching && (data.isPlaceholderData || !data.data) ? t('expert.loading', { count: data.loaded }) : null;
  const railWidth = px(prefs.railWidth, scale);
  const panelWidth = px(panelWidthOf(prefs, tier), scale);
  const side = (
    <SidePanel
      t={t}
      tab={prefs.panelTab}
      tab2={prefs.panelTab2}
      split={prefs.panelSplit}
      canSplit={tier === 'wide'}
      badges={{ changes: draftCount }}
      onTab={(tab) => patchPrefs({ panelTab: tab })}
      onTab2={(tab) => patchPrefs({ panelTab2: tab })}
      onSplit={(split) => patchPrefs({ panelSplit: split })}
      onClose={compact ? () => setPanelOpen(false) : undefined}
      render={renderTab}
    />
  );
  const rail = (
    <FilterRail
      t={t}
      filters={filters}
      onChange={setFilters}
      facets={facets}
      accounts={lookups.accounts}
      categories={lookups.categories}
      members={lookups.members}
      onFold={() => setRailOpen(false)}
    />
  );

  return (
    <div className="fixed inset-0 flex flex-col overflow-hidden bg-page text-ink">
      <TopBar
        t={t}
        householdName={household.name}
        onBack={() => (dirty ? setDialog({ kind: 'leave' }) : leave('keep'))}
        period={
          <PeriodControl
            t={t}
            period={period}
            today={today}
            onChange={changePeriod}
            open={periodOpen}
            onOpenChange={setPeriodOpen}
            compact={compact}
            alt={alt}
          />
        }
        search={filters.search}
        onSearch={(search) => setFilters((f) => ({ ...f, search }))}
        searchRef={searchEl}
        view={
          <>
            <ViewMenu
              t={t}
              density={prefs.density}
              onDensity={(density) => patchPrefs({ density })}
              scale={prefs.scale}
              onScale={(s) => patchPrefs({ scale: s })}
              viewport={viewport}
              groupBy={prefs.groupBy}
              onGroupBy={(groupBy) => {
                patchPrefs({ groupBy });
                setCollapsed(new Set());
              }}
            />
            <ColumnsMenu t={t} prefs={prefs.columns} tier={tier} onChange={(columns: ColumnPrefs) => patchPrefs({ columns })} />
          </>
        }
        draftCount={draftCount}
        canUndo={undoable}
        canRedo={redoable}
        onUndo={() => !held() && dispatch({ type: 'undo' })}
        onRedo={() => !held() && dispatch({ type: 'redo' })}
        onDiscard={() => setDialog({ kind: 'discard' })}
        onSave={() => void save()}
        saving={saving}
        progress={saveProgress}
        onHelp={() => setDialog({ kind: 'help' })}
        panelOpen={panelOpen}
        onTogglePanel={() => setPanelOpen(!panelOpen)}
        status={status}
        narrow={compact}
        modLabel={mod}
        confirm={confirmText ? { count: confirmNotice.total, text: confirmText } : null}
        onNewRow={addRow}
      />

      <div className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden">
        {compact || !railOpen ? (
          <div className="shrink-0 border-r border-line" style={{ width: px(RAIL.folded, scale) }}>
            <FoldedRail t={t} active={activeFilterCount(filters)} onOpen={() => setRailOpen(true)} />
          </div>
        ) : null}
        {railOpen && !compact ? (
          <>
            <div className="shrink-0 border-r border-line" style={{ width: railWidth }}>
              {rail}
            </div>
            <Splitter label={t('expert.resize.rail')} value={prefs.railWidth} min={RAIL.min} max={RAIL.max} defaultValue={RAIL.width} edge="left" scale={scale} onChange={(w) => patchPrefs({ railWidth: w })} />
          </>
        ) : null}
        {railOpen && compact ? (
          <div className="absolute inset-y-0 z-40 border-r border-line shadow-2xl" style={{ left: px(RAIL.folded, scale), width: railWidth }}>
            {rail}
          </div>
        ) : null}

        <main
          className="relative flex min-w-0 flex-1 flex-col"
          aria-busy={data.isFetching || undefined}
          // Back to the table: the filter drawer has done its job.
          onPointerDownCapture={railDrawer ? () => setRailDrawer(false) : undefined}
        >
          {progress && data.data ? <div className="absolute inset-x-0 top-0 z-30 h-0.5 animate-pulse bg-accent" aria-hidden="true" /> : null}
          {recAccount ? (
            <ModeBar icon={<Scale className="size-4" aria-hidden="true" />} text={t('expert.rec.bar', { account: accountLabel(recAccount.id, lookups) })} action={t('expert.rec.close')} onAction={closeReconcile} />
          ) : null}
          {filters.pinned ? (
            <ModeBar
              icon={<Filter className="size-4" aria-hidden="true" />}
              // A pinned new row that was dropped from the draft (kept one of a duplicate) is no longer counted.
              text={t('expert.pinned.count', { label: filters.pinned.label, count: filters.pinned.keys.filter((k) => rowByKey.has(k)).length })}
              action={t('expert.pinned.clear')}
              onAction={() => {
                setFilters((f) => ({ ...f, pinned: null }));
                setDupOpen(null);
              }}
            />
          ) : null}
          <div className="min-h-0 flex-1">{body}</div>
        </main>

        {panelOpen && !compact ? (
          <>
            <Splitter
              label={t('expert.resize.side')}
              value={panelWidthOf(prefs, tier)}
              min={PANEL.min}
              max={PANEL.max}
              defaultValue={tier === 'wide' ? PANEL.wideWidth : PANEL.width}
              edge="right"
              scale={scale}
              onChange={(w) => patchPrefs({ panelWidth: { ...prefs.panelWidth, [tier]: w } })}
            />
            <div className="shrink-0 border-l border-line" style={{ width: panelWidth }}>
              {side}
            </div>
          </>
        ) : null}
        {panelOpen && compact ? (
          <div className="absolute inset-y-0 right-0 z-40 border-l border-line shadow-2xl" style={{ width: panelWidth }}>
            {side}
          </div>
        ) : null}
      </div>

      <StatusBar t={t} shown={filtered.length} total={rows.length} selected={checkedAll.length} stats={stats} withDraft={dirty} progress={progress} />
      <ToastView toast={toast} onDismiss={dismiss} dismissLabel={t('expert.dismiss')} />

      <ShortcutSheet t={t} open={dialog?.kind === 'help'} onClose={() => setDialog(null)} mod={mod} alt={alt} />
      {toolDialog?.kind === 'import' ? (
        <ImportDialog
          t={t}
          initial={toolDialog.text}
          existing={rows}
          draftOps={draftCount}
          maxOps={MAX_OPS}
          timezone={timezone}
          myMemberId={myMemberId}
          accounts={lookups.accounts}
          categories={lookups.categories}
          members={lookups.members}
          words={words}
          choices={importChoices}
          defaultAccountId={newRowValues(cursorRow?.tx ?? null, prefillCtx).accountId ?? null}
          onImport={importRows}
          onClose={() => setToolDialog(null)}
        />
      ) : null}
      {toolDialog?.kind === 'statement' ? (
        <Suspense fallback={null}>
          <StatementDialog {...statementHost()} />
        </Suspense>
      ) : null}
      {toolDialog?.kind === 'split' ? renderSplit(toolDialog.key) : null}
      {toolDialog?.kind === 'merge' ? renderMerge(toolDialog.keys) : null}
      <SaveConfirmDialog
        t={t}
        open={dialog?.kind === 'save'}
        counts={dialog?.kind === 'save' ? dialog.counts : null}
        parts={dialog?.kind === 'save' ? dialog.parts : 1}
        notice={dialog?.kind === 'save' ? dialog.notice : null}
        impact={dialog?.kind === 'save' ? dialog.impact : null}
        onCancel={() => {
          setDialog(null);
          focusGrid();
        }}
        onConfirm={() => {
          if (dialog?.kind !== 'save') return;
          const { only, then } = dialog;
          setDialog(null);
          focusGrid();
          void save(only, true).then((r) => then?.(r === true));
        }}
      />
      <DiscardDialog
        t={t}
        open={dialog?.kind === 'discard'}
        count={draftCount}
        onCancel={() => setDialog(null)}
        onConfirm={() => {
          applyTold(buildDiscard(draft), t('expert.discarded'));
          setDialog(null);
          focusGrid();
        }}
      />
      <UnsavedDialog
        t={t}
        open={dialog?.kind === 'leave'}
        title={t('expert.leave.title')}
        body={t('expert.leave.body', { count: draftCount })}
        saveLabel={t('expert.leave.save')}
        discardLabel={t('expert.leave.discard')}
        saving={saving}
        onStay={() => setDialog(null)}
        onDiscard={() => leave('drop')}
        onSave={() => {
          const after = (ok: boolean) => (ok ? leave('drop') : setDialog(null));
          void save(undefined, false, after).then((r) => r !== 'asked' && after(r));
        }}
      />
      <UnsavedDialog
        t={t}
        open={dialog?.kind === 'period'}
        title={t('expert.periodGuard.title')}
        body={t('expert.periodGuard.body', { count: draftCount })}
        saveLabel={t('expert.periodGuard.save')}
        discardLabel={t('expert.periodGuard.discard')}
        saving={saving}
        onStay={() => setDialog(null)}
        onDiscard={() => {
          if (dialog?.kind === 'period') takePeriod(dialog.next, dialog.preset);
          setDialog(null);
        }}
        onSave={() => {
          const asked = dialog?.kind === 'period' ? dialog : null;
          const after = (ok: boolean) => {
            setDialog(null);
            if (ok && asked) takePeriod(asked.next, asked.preset);
          };
          void save(undefined, false, after).then((r) => r !== 'asked' && after(r));
        }}
      />
    </div>
  );
}

/** A strip above the grid for a mode that narrows it (a reconciliation, a pinned set of rows). */
function ModeBar({ icon, text, action, onAction }: { icon: ReactNode; text: string; action: string; onAction: () => void }) {
  return (
    <div className="flex h-9 shrink-0 items-center gap-2 border-b border-line bg-accent-soft px-3 text-[0.8125rem]" role="status">
      <span className="text-accent">{icon}</span>
      <span className="min-w-0 flex-1 truncate font-medium">{text}</span>
      <Btn size="sm" variant="ghost" onClick={onAction}>
        {action}
      </Btn>
    </div>
  );
}
