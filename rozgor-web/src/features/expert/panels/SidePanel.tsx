/**
 * The right panel: "Tanlov" (the row or the selected rows), "Oʻzgarishlar" (the draft), "Xulosa"
 * (the period's totals), "Vositalar" (new rows, paste, duplicates, split and merge, reconciliation). On a wide screen it can show two sections at once, one above the other.
 */
import { useId, type ReactNode } from 'react';
import { Rows2, Square, X } from 'lucide-react';
import { PANEL_TABS, type PanelTab } from '../model/prefs';
import type { ExpertT } from '../i18n';
import { IconButton } from '../ui/primitives';
import { cx } from '../ui/cx';

export function SidePanel({
  t,
  tab,
  tab2,
  split,
  canSplit,
  badges,
  onTab,
  onTab2,
  onSplit,
  onClose,
  render,
}: {
  t: ExpertT;
  tab: PanelTab;
  tab2: PanelTab;
  split: boolean;
  canSplit: boolean;
  badges: Partial<Record<PanelTab, number>>;
  onTab: (tab: PanelTab) => void;
  onTab2: (tab: PanelTab) => void;
  onSplit: (split: boolean) => void;
  onClose?: () => void;
  render: (tab: PanelTab) => ReactNode;
}) {
  const twoSections = canSplit && split;
  // The lower section never repeats the upper one.
  const lower = tab2 === tab ? (PANEL_TABS.find((x) => x !== tab) ?? 'changes') : tab2;
  return (
    <aside aria-label={t(`expert.tab.${tab}`)} className="flex h-full min-h-0 flex-col bg-surface">
      <Section t={t} tabs={PANEL_TABS} current={tab} badges={badges} onTab={onTab} grow={twoSections ? 3 : 1}>
        <div className="ml-auto flex items-center gap-0.5 pr-1">
          {canSplit ? (
            <IconButton label={twoSections ? t('expert.side.single') : t('expert.side.split')} onClick={() => onSplit(!twoSections)}>
              {twoSections ? <Square className="size-4" aria-hidden="true" /> : <Rows2 className="size-4" aria-hidden="true" />}
            </IconButton>
          ) : null}
          {onClose ? (
            <IconButton label={t('expert.side.close')} onClick={onClose}>
              <X className="size-4" aria-hidden="true" />
            </IconButton>
          ) : null}
        </div>
        {render(tab)}
      </Section>
      {twoSections ? (
        <Section t={t} tabs={PANEL_TABS.filter((x) => x !== tab)} current={lower} badges={badges} onTab={onTab2} grow={2} bordered>
          {null}
          {render(lower)}
        </Section>
      ) : null}
    </aside>
  );
}

function Section({
  t,
  tabs,
  current,
  badges,
  onTab,
  grow,
  bordered,
  children,
}: {
  t: ExpertT;
  tabs: readonly PanelTab[];
  current: PanelTab;
  badges: Partial<Record<PanelTab, number>>;
  onTab: (tab: PanelTab) => void;
  grow: number;
  bordered?: boolean;
  children: [ReactNode, ReactNode];
}) {
  const id = useId();
  const [tools, body] = children;
  return (
    <section className={cx('flex min-h-0 flex-col', bordered && 'border-t-4 border-surface-muted')} style={{ flexGrow: grow, flexBasis: 0 }}>
      <div className="flex h-10 shrink-0 items-center border-b border-line pl-2">
        <div
          role="tablist"
          aria-orientation="horizontal"
          className="flex h-full min-w-0 items-stretch gap-0.5 overflow-x-auto [scrollbar-width:none]"
          onKeyDown={(e) => {
            if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
            e.preventDefault();
            const at = tabs.indexOf(current);
            const next = tabs[(at + (e.key === 'ArrowRight' ? 1 : tabs.length - 1)) % tabs.length]!;
            onTab(next);
            document.getElementById(`${id}-${next}`)?.focus();
          }}
        >
          {tabs.map((tab) => (
            <button
              key={tab}
              id={`${id}-${tab}`}
              type="button"
              role="tab"
              aria-selected={tab === current}
              aria-controls={`${id}-panel`}
              tabIndex={tab === current ? 0 : -1}
              onClick={() => onTab(tab)}
              className={cx(
                'relative flex shrink-0 items-center gap-1.5 px-2 text-sm whitespace-nowrap transition-colors',
                tab === current ? 'font-semibold text-ink after:absolute after:inset-x-2 after:bottom-0 after:h-0.5 after:rounded-full after:bg-accent' : 'text-ink-muted hover:text-ink',
              )}
            >
              {t(`expert.tab.${tab}`)}
              {badges[tab] ? <span className="rounded-full bg-changed-soft px-1.5 text-[0.6875rem] leading-4 font-semibold text-changed tabular">{badges[tab]}</span> : null}
            </button>
          ))}
        </div>
        <div className="ml-auto flex shrink-0 items-center">{tools}</div>
      </div>
      <div id={`${id}-panel`} role="tabpanel" aria-labelledby={`${id}-${current}`} className="min-h-0 flex-1 overflow-y-auto">
        {body}
      </div>
    </section>
  );
}
