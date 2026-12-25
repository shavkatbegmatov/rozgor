/**
 * The workbench's dialogs: the keyboard sheet, leaving with unsaved changes, changing the period with
 * unsaved changes, discarding the whole draft, and confirming a large or deleting save (or one that
 * touches reconciled rows).
 */
import { Fragment, type ReactNode } from 'react';
import type { ExpertKey, ExpertT } from '../i18n';
import type { MarkImpact } from '../model/marks';
import { MAX_OPS, type OpCounts } from '../model/ops';
import { Dialog } from '../ui/Dialog';
import { Btn, Kbd } from '../ui/primitives';

type Shortcut = { keys: ReactNode[][]; label: ExpertKey };

export function ShortcutSheet({ t, open, onClose, mod, alt }: { t: ExpertT; open: boolean; onClose: () => void; mod: string; alt: string }) {
  const k = (...keys: string[]) => keys.map((key) => <Kbd key={key}>{key}</Kbd>);
  const groups: { title: ExpertKey; items: Shortcut[] }[] = [
    {
      title: 'expert.keys.navigate',
      items: [
        { keys: [k('↑', '↓', '←', '→')], label: 'expert.keys.move' },
        { keys: [k('Home'), k('End')], label: 'expert.keys.rowEdge' },
        { keys: [k(mod, 'Home'), k(mod, 'End')], label: 'expert.keys.gridEdge' },
        { keys: [k('PgUp'), k('PgDn')], label: 'expert.keys.page' },
      ],
    },
    {
      title: 'expert.keys.editing',
      items: [
        { keys: [k('Enter'), k('F2')], label: 'expert.keys.edit' },
        { keys: [k('A…Z', '0…9')], label: 'expert.keys.typeToEdit' },
        { keys: [k('Enter')], label: 'expert.keys.commitDown' },
        { keys: [k('Tab'), k('Shift', 'Tab')], label: 'expert.keys.commitNext' },
        { keys: [k('Esc')], label: 'expert.keys.cancel' },
        { keys: [k(mod, 'D')], label: 'expert.keys.fill' },
        { keys: [k('Delete')], label: 'expert.keys.delete' },
        { keys: [k('Insert'), k(mod, 'Enter')], label: 'expert.keys.newRow' },
        { keys: [k(mod, 'V')], label: 'expert.keys.paste' },
        { keys: [k('Enter')], label: 'expert.keys.cycleType' },
      ],
    },
    {
      title: 'expert.keys.selecting',
      items: [
        { keys: [k('Space')], label: 'expert.keys.toggle' },
        { keys: [k('Shift', '↑'), k('Shift', '↓')], label: 'expert.keys.extend' },
        { keys: [[<Kbd key="m">{mod}</Kbd>, <span key="c" className="text-xs text-ink-muted">{t('expert.keys.click')}</span>]], label: 'expert.keys.toggleClick' },
        { keys: [k(mod, 'A')], label: 'expert.keys.all' },
        { keys: [k('Esc')], label: 'expert.keys.clearSelection' },
        { keys: [k(mod, 'C')], label: 'expert.keys.copy' },
      ],
    },
    {
      title: 'expert.keys.general',
      items: [
        { keys: [k(mod, 'Z')], label: 'expert.keys.undo' },
        { keys: [k(mod, 'Y'), k(mod, 'Shift', 'Z')], label: 'expert.keys.redo' },
        { keys: [k(mod, 'S')], label: 'expert.keys.save' },
        { keys: [k('/'), k(mod, 'F')], label: 'expert.keys.search' },
        { keys: [k('?')], label: 'expert.keys.help' },
      ],
    },
    {
      title: 'expert.keys.period',
      items: [
        { keys: [k(alt, 'PgUp'), k(alt, 'PgDn')], label: 'expert.keys.periodStep' },
        { keys: [k(alt, 'P')], label: 'expert.keys.periodOpen' },
        { keys: [k('↑', '↓', '←', '→', 'Enter')], label: 'expert.keys.periodMove' },
        { keys: [k('PgUp'), k('PgDn')], label: 'expert.keys.periodYear' },
        { keys: [k('Esc')], label: 'expert.keys.periodClose' },
      ],
    },
  ];
  return (
    <Dialog open={open} title={t('expert.keys.title')} onClose={onClose} closeLabel={t('expert.dismiss')} size="lg">
      <div className="grid grid-cols-2 gap-x-8 gap-y-5">
        {groups.map((g) => (
          <section key={g.title}>
            <h3 className="mb-2 text-xs font-semibold text-ink-muted">{t(g.title)}</h3>
            <dl className="space-y-1.5">
              {g.items.map((item) => (
                <div key={item.label} className="flex items-center justify-between gap-3">
                  <dt className="min-w-0 text-sm">{t(item.label)}</dt>
                  <dd className="flex shrink-0 items-center gap-1.5">
                    {item.keys.map((combo, i) => (
                      <Fragment key={i}>
                        {i > 0 ? <span className="text-xs text-ink-muted">/</span> : null}
                        <span className="flex items-center gap-0.5">{combo}</span>
                      </Fragment>
                    ))}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
      </div>
    </Dialog>
  );
}

/** Three ways out of a step that would lose unsaved changes. */
export function UnsavedDialog({
  t,
  open,
  title,
  body,
  saveLabel,
  discardLabel,
  onSave,
  onDiscard,
  onStay,
  saving,
}: {
  t: ExpertT;
  open: boolean;
  title: string;
  body: string;
  saveLabel: string;
  discardLabel: string;
  onSave: () => void;
  onDiscard: () => void;
  onStay: () => void;
  saving: boolean;
}) {
  return (
    <Dialog
      open={open}
      title={title}
      onClose={onStay}
      closeLabel={t('expert.leave.stay')}
      footer={
        <>
          <Btn variant="danger" onClick={onDiscard} disabled={saving}>
            {discardLabel}
          </Btn>
          <Btn onClick={onStay} disabled={saving} data-autofocus>
            {t('expert.leave.stay')}
          </Btn>
          <Btn variant="primary" onClick={onSave} disabled={saving}>
            {saveLabel}
          </Btn>
        </>
      }
    >
      <p className="text-ink-muted">{body}</p>
    </Dialog>
  );
}

export function DiscardDialog({ t, open, count, onConfirm, onCancel }: { t: ExpertT; open: boolean; count: number; onConfirm: () => void; onCancel: () => void }) {
  return (
    <Dialog
      open={open}
      title={t('expert.discard.title')}
      onClose={onCancel}
      closeLabel={t('common.cancel')}
      footer={
        <>
          <Btn onClick={onCancel} data-autofocus>
            {t('common.cancel')}
          </Btn>
          <Btn variant="danger" onClick={onConfirm}>
            {t('expert.discard')}
          </Btn>
        </>
      }
    >
      <p className="text-ink-muted">{t('expert.discard.body', { count })}</p>
    </Dialog>
  );
}

/**
 * A save that deletes rows or sends many operations: what it will do, per kind, before anything is
 * sent. Save has the focus, so Enter confirms; Escape cancels.
 */
export function SaveConfirmDialog({
  t,
  open,
  counts,
  parts: batches,
  notice,
  impact,
  onConfirm,
  onCancel,
}: {
  t: ExpertT;
  open: boolean;
  counts: OpCounts | null;
  /** How many batches it takes: more than one goes in parts, one after another. */
  parts: number;
  /** Transfers that will ask someone to confirm (null: none). */
  notice: string | null;
  /** Reconciled rows the save changes, and rows it puts into reconciled periods. */
  impact: MarkImpact | null;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const parts = counts
    ? [
        counts.update > 0 ? t('expert.saveConfirm.edits', { count: counts.update }) : null,
        counts.delete > 0 ? t('expert.saveConfirm.deletes', { count: counts.delete }) : null,
        counts.create > 0 ? t('expert.saveConfirm.creates', { count: counts.create }) : null,
      ].filter((p): p is string => p !== null)
    : [];
  return (
    <Dialog
      open={open}
      title={t('expert.saveConfirm.title')}
      onClose={onCancel}
      closeLabel={t('common.cancel')}
      footer={
        <>
          <Btn onClick={onCancel}>{t('common.cancel')}</Btn>
          <Btn variant="primary" onClick={onConfirm} data-autofocus>
            {t('expert.save')}
          </Btn>
        </>
      }
    >
      <p className="text-base font-semibold tabular">{parts.join(' · ')}</p>
      {batches > 1 ? <p className="mt-2 text-sm text-ink-muted">{t('expert.saveConfirm.parts', { parts: batches, max: MAX_OPS })}</p> : null}
      {counts && counts.delete > 0 ? <p className="mt-2 text-sm text-danger">{t('expert.saveConfirm.deleteNote')}</p> : null}
      {impact && impact.losing > 0 ? <p className="mt-2 rounded-lg bg-warning-soft px-3 py-2 text-sm">{t('expert.saveConfirm.marks', { count: impact.losing })}</p> : null}
      {impact && impact.entering > 0 ? <p className="mt-2 rounded-lg bg-warning-soft px-3 py-2 text-sm">{t('expert.saveConfirm.enters', { count: impact.entering })}</p> : null}
      {notice ? <p className="mt-2 text-sm text-ink-muted">{notice}</p> : null}
    </Dialog>
  );
}
