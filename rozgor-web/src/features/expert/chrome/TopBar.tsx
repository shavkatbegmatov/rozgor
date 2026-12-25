/**
 * The workbench's top bar: back to the app, where we are, the period, search, how it looks, the draft
 * (undo, redo, discard, save) and help. Beside Save: how many confirmation requests the save will send.
 */
import type { ReactNode, Ref } from 'react';
import { ArrowLeft, CloudOff, Keyboard, PanelRightClose, PanelRightOpen, Plus, Redo2, RotateCw, Save, Search, Send, Trash2, Undo2, X } from 'lucide-react';
import { Spinner } from '../../../ui/Spinner';
import type { ExpertT } from '../i18n';
import { Btn, IconButton, Kbd } from '../ui/primitives';
import { cx } from '../ui/cx';

export function TopBar({
  t,
  householdName,
  onBack,
  period,
  search,
  onSearch,
  searchRef,
  view,
  draftCount,
  confirm,
  onNewRow,
  canUndo,
  canRedo,
  onUndo,
  onRedo,
  onDiscard,
  onSave,
  saving,
  progress,
  onHelp,
  panelOpen,
  onTogglePanel,
  status,
  narrow,
  modLabel,
}: {
  t: ExpertT;
  householdName: string;
  onBack: () => void;
  period: ReactNode;
  search: string;
  onSearch: (q: string) => void;
  searchRef: Ref<HTMLInputElement>;
  view: ReactNode;
  draftCount: number;
  /** Transfers that will ask someone to confirm (count, and the sentence that says to whom). */
  confirm: { count: number; text: string } | null;
  onNewRow: () => void;
  canUndo: boolean;
  canRedo: boolean;
  onUndo: () => void;
  onRedo: () => void;
  onDiscard: () => void;
  onSave: () => void;
  saving: boolean;
  /** A save in parts: operations written so far, and all of them. */
  progress: { done: number; total: number } | null;
  onHelp: () => void;
  panelOpen: boolean;
  onTogglePanel: () => void;
  status: { kind: 'idle' } | { kind: 'refreshing' } | { kind: 'error'; retry: () => void };
  /** The compact tier: fewer words. */
  narrow: boolean;
  modLabel: string;
}) {
  return (
    <header className="flex h-12 shrink-0 items-center gap-2 border-b border-line bg-surface px-2">
      <IconButton label={t('expert.back')} onClick={onBack}>
        <ArrowLeft className="size-4.5" aria-hidden="true" />
      </IconButton>
      <div className="mr-1 min-w-0 leading-tight">
        <h1 className="truncate text-[0.9375rem] font-semibold">{t('expert.title')}</h1>
        <p className="max-w-48 truncate text-xs text-ink-muted">{householdName}</p>
      </div>

      {period}

      <div className="relative ml-1 max-w-md min-w-40 flex-1">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
        <input
          ref={searchRef}
          type="search"
          aria-label={t('expert.search.label')}
          placeholder={t('expert.search.placeholder')}
          value={search}
          onChange={(e) => onSearch(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Escape' && search) {
              e.preventDefault();
              e.stopPropagation();
              onSearch('');
            }
          }}
          className="h-8 w-full rounded-lg border border-line bg-surface-muted pr-14 pl-8 text-sm outline-none placeholder:text-ink-muted focus:border-accent focus:bg-surface [&::-webkit-search-cancel-button]:hidden"
        />
        <span className="absolute top-1/2 right-1.5 flex -translate-y-1/2 items-center gap-1">
          {search ? (
            <IconButton label={t('expert.search.clear')} className="size-6" onClick={() => onSearch('')}>
              <X className="size-3.5" aria-hidden="true" />
            </IconButton>
          ) : (
            <span aria-hidden="true" className="pointer-events-none">
              <Kbd>/</Kbd>
            </span>
          )}
        </span>
      </div>

      <div className="ml-auto flex flex-none items-center gap-1">
        {status.kind === 'refreshing' ? (
          <span className="mr-1 flex items-center gap-1.5 text-xs whitespace-nowrap text-ink-muted" role="status">
            <Spinner size={14} />
            {narrow ? null : t('expert.refreshing')}
          </span>
        ) : status.kind === 'error' ? (
          <button
            type="button"
            onClick={status.retry}
            className="mr-1 inline-flex h-7 items-center gap-1.5 rounded-full bg-danger-soft px-2.5 text-xs font-medium whitespace-nowrap text-danger"
          >
            <CloudOff className="size-3.5" aria-hidden="true" />
            {t('expert.loadError')}
            <RotateCw className="size-3.5" aria-hidden="true" />
            <span className="sr-only">{t('common.retry')}</span>
          </button>
        ) : null}

        <Btn size="sm" variant="ghost" onClick={onNewRow} disabled={saving} title={`${t('expert.newRow')} (Insert)`} icon={<Plus className="size-4" aria-hidden="true" />}>
          <span className={cx(narrow && 'sr-only')}>{t('expert.newRow')}</span>
        </Btn>

        {view}

        <span className="mx-1 h-5 w-px bg-line" aria-hidden="true" />

        <span className={cx('mr-1 flex items-center gap-1.5 text-xs whitespace-nowrap', draftCount > 0 ? 'text-ink' : 'text-ink-muted')} role="status" aria-live="polite">
          <span className={cx('size-2 rounded-full', draftCount > 0 ? 'bg-changed' : 'bg-positive')} aria-hidden="true" />
          <span className={cx(narrow && 'sr-only')}>{draftCount > 0 ? t('expert.draft.count', { count: draftCount }) : t('expert.draft.clean')}</span>
        </span>
        <IconButton label={`${t('expert.undo')} (${modLabel}+Z)`} disabled={!canUndo || saving} onClick={onUndo}>
          <Undo2 className="size-4" aria-hidden="true" />
        </IconButton>
        <IconButton label={`${t('expert.redo')} (${modLabel}+Y)`} disabled={!canRedo || saving} onClick={onRedo}>
          <Redo2 className="size-4" aria-hidden="true" />
        </IconButton>
        <IconButton label={t('expert.discard')} tone="danger" disabled={draftCount === 0 || saving} onClick={onDiscard}>
          <Trash2 className="size-4" aria-hidden="true" />
        </IconButton>
        {confirm && confirm.count > 0 ? (
          <span title={confirm.text} className="ml-1 inline-flex h-7 items-center gap-1 rounded-full bg-accent-soft px-2 text-xs font-medium text-accent tabular">
            <Send className="size-3.5" aria-hidden="true" />
            <span aria-hidden="true">{confirm.count}</span>
            <span className="sr-only">{confirm.text}</span>
          </span>
        ) : null}
        <Btn
          variant="primary"
          disabled={draftCount === 0 || saving}
          onClick={onSave}
          title={`${t('expert.save')} (${modLabel}+S)`}
          icon={saving ? <Spinner size={14} /> : <Save className="size-4" aria-hidden="true" />}
          className="ml-1"
        >
          {!saving ? (
            t('expert.save')
          ) : progress ? (
            <>
              <span className={cx('tabular', narrow && 'sr-only')}>{t('expert.savingParts', progress)}</span>
              {narrow ? (
                <span className="tabular" aria-hidden="true">
                  {progress.done} / {progress.total}
                </span>
              ) : null}
            </>
          ) : (
            t('expert.saving')
          )}
          {draftCount > 0 && !saving ? <span className="rounded-full bg-accent-ink/20 px-1.5 text-xs tabular">{draftCount}</span> : null}
        </Btn>

        <span className="mx-1 h-5 w-px bg-line" aria-hidden="true" />

        <IconButton label={`${t('expert.help')} (?)`} onClick={onHelp}>
          <Keyboard className="size-4" aria-hidden="true" />
        </IconButton>
        <IconButton label={panelOpen ? t('expert.side.close') : t('expert.side.open')} active={panelOpen} onClick={onTogglePanel}>
          {panelOpen ? <PanelRightClose className="size-4" aria-hidden="true" /> : <PanelRightOpen className="size-4" aria-hidden="true" />}
        </IconButton>
      </div>
    </header>
  );
}
