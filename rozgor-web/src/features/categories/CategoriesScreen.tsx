import { useState } from 'react';
import { Archive, ChevronDown, ChevronRight, Plus, Undo2 } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { useCategories, useCreateCategory, useUpdateCategory } from '../../api/ledger';
import type { Category, CategoryKind, CategoryUpdate } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { CategoryIcon, IconBadge } from '../../ui/CategoryIcon';
import { ICON_KEYS } from '../../ui/categoryIcons';
import { Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';

const NAME_MAX = 60;

function categoryErrorKey(error: unknown): MessageKey {
  // 422 archived here means: restoring a subcategory whose parent is still archived.
  if (error instanceof ApiError && error.code === 'archived') return 'category.err.parentArchived';
  return errorKey(error);
}

type Editing = { mode: 'new'; kind: CategoryKind } | { mode: 'edit'; category: Category };

const rowClass =
  'relative flex min-h-14 w-full items-center gap-3 px-4 py-2 text-left hover:bg-surface-muted disabled:hover:bg-transparent ' +
  "[&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";

export function CategoriesScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const categories = useCategories(current.household.id);
  const [kind, setKind] = useState<CategoryKind>('expense');
  const [editing, setEditing] = useState<Editing | null>(null);
  const [showArchived, setShowArchived] = useState(false);
  const canManage = current.can('ledger.manage');

  // "Sirli xarajat" (systemKey secret) belongs to the system: never listed, edited or restored here.
  const all = (categories.data ?? []).filter((c) => c.kind === kind && c.systemKey !== 'secret');
  const tops = all.filter((c) => c.parentId === null && !c.archived);
  const archivedGroups = archivedTree(all);
  const archivedCount = all.filter((c) => c.archived).length;

  const row = (c: Category, child = false, label: string = c.name) => (
    <button key={c.id} type="button" className={rowClass} disabled={!canManage} onClick={() => setEditing({ mode: 'edit', category: c })}>
      {child ? <span className="w-4 shrink-0" aria-hidden="true" /> : null}
      <IconBadge icon={c.icon} size={child ? 32 : 40} tone="muted" />
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {canManage ? <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" /> : null}
    </button>
  );

  return (
    <>
      <ScreenHeader
        title={t('categories.title')}
        back
        actions={
          canManage ? (
            <button type="button" className={`-mr-2 ${iconButton} text-accent`} aria-label={t('categories.add')} onClick={() => setEditing({ mode: 'new', kind })}>
              <Plus size={24} aria-hidden="true" />
            </button>
          ) : null
        }
      />
      <div className="mb-4">
        <Segmented
          label={t('categories.kind')}
          value={kind}
          onChange={setKind}
          options={[
            { value: 'expense', label: t('tx.type.expense') },
            { value: 'income', label: t('tx.type.income') },
          ]}
        />
      </div>
      {categories.isPending ? <LoadingState /> : null}
      {categories.isError ? <ErrorState error={categories.error} onRetry={() => void categories.refetch()} /> : null}
      {categories.isSuccess ? (
        <div className="mb-6 overflow-hidden rounded-2xl bg-surface">
          {tops.length === 0 ? <p className="px-4 py-4 text-ink-muted">{t('tx.noCategories')}</p> : null}
          {tops.flatMap((top) => [row(top), ...all.filter((c) => c.parentId === top.id && !c.archived).map((c) => row(c, true))])}
        </div>
      ) : null}

      {archivedCount > 0 ? (
        <section className="mb-6">
          <button
            type="button"
            aria-expanded={showArchived}
            onClick={() => setShowArchived((v) => !v)}
            className="flex min-h-11 w-full items-center gap-1 px-4 text-[14px] text-ink-muted"
          >
            {showArchived ? <ChevronDown size={18} aria-hidden="true" /> : <ChevronRight size={18} aria-hidden="true" />}
            {t('categories.archived', { count: archivedCount })}
          </button>
          {showArchived ? (
            <div className="overflow-hidden rounded-2xl bg-surface opacity-80">
              {archivedGroups.flatMap(({ parent, children, parentActive }) =>
                parentActive
                  ? // The parent is in use again; its subcategory stays archived until restored on its own.
                    children.map((c) => row(c, false, `${parent.name} · ${c.name}`))
                  : [row(parent), ...children.map((c) => row(c, true))],
              )}
            </div>
          ) : null}
        </section>
      ) : null}

      {editing ? (
        <CategorySheet
          key={editing.mode === 'edit' ? editing.category.id : 'new'}
          editing={editing}
          all={categories.data ?? []}
          onClose={() => setEditing(null)}
        />
      ) : null}
    </>
  );
}

/**
 * The archived list as a tree: an archived parent with all its subcategories under it (archiving a
 * parent archives its children), and archived subcategories of an active parent labelled with it.
 */
function archivedTree(all: readonly Category[]) {
  const groups: { parent: Category; children: Category[]; parentActive: boolean }[] = [];
  for (const parent of all) {
    if (parent.parentId !== null) continue;
    const children = all.filter((c) => c.parentId === parent.id && (parent.archived || c.archived));
    if (parent.archived) groups.push({ parent, children, parentActive: false });
    else if (children.length > 0) groups.push({ parent, children, parentActive: true });
  }
  return groups;
}

function CategorySheet({ editing, all, onClose }: { editing: Editing; all: readonly Category[]; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const create = useCreateCategory(household.id);
  const update = useUpdateCategory(household.id);
  const original = editing.mode === 'edit' ? editing.category : null;
  const kind = original?.kind ?? (editing.mode === 'new' ? editing.kind : 'expense');
  const [name, setName] = useState(original?.name ?? '');
  const [icon, setIcon] = useState<string>(original?.icon ?? 'tag');
  const [parentId, setParentId] = useState<number | null>(original?.parentId ?? null);
  const [submitted, setSubmitted] = useState(false);
  // The server counts archived subcategories too, so they block moving this category under another.
  const hasChildren = !!original && all.some((c) => c.parentId === original.id);
  const parentOfOriginal = all.find((c) => c.id === original?.parentId);
  // A subcategory cannot be restored while its parent is archived (422 archived).
  const parentArchived = !!original?.archived && !!parentOfOriginal?.archived;
  const archivedChildren = original ? all.filter((c) => c.parentId === original.id && c.archived).length : 0;
  const parents = all.filter((c) => c.kind === kind && c.parentId === null && !c.archived && c.id !== original?.id);
  const trimmed = name.trim();
  const nameError = !submitted ? null : !trimmed ? t('category.err.nameRequired') : trimmed.length > NAME_MAX ? t('category.err.nameTooLong') : null;
  const mutation = original ? update : create;

  const done = () => {
    haptic('success');
    onClose();
  };

  const save = () => {
    setSubmitted(true);
    if (!trimmed || trimmed.length > NAME_MAX) return haptic('error');
    if (!original) {
      void create.mutateAsync({ kind, name: trimmed, icon, ...(parentId !== null ? { parentId } : {}) }).then(done, () => haptic('error'));
      return;
    }
    const body: CategoryUpdate = {};
    if (trimmed !== original.name) body.name = trimmed;
    if (icon !== original.icon) body.icon = icon;
    if (parentId !== original.parentId) body.parentId = parentId;
    if (Object.keys(body).length === 0) return onClose();
    void update.mutateAsync({ id: original.id, body }).then(done, () => haptic('error'));
  };

  const setArchived = (archived: boolean) => {
    if (!original) return;
    void update.mutateAsync({ id: original.id, body: { archived } }).then(done, () => haptic('error'));
  };

  return (
    <Sheet
      open
      onClose={onClose}
      title={original ? t('category.edit') : t(kind === 'expense' ? 'category.newExpense' : 'category.newIncome')}
      footer={
        <div className="flex flex-col gap-2">
          <Button block loading={mutation.isPending} onClick={save}>
            {t('common.save')}
          </Button>
          {original ? (
            original.archived ? (
              <>
                <Button
                  variant="secondary"
                  block
                  disabled={parentArchived}
                  icon={<Undo2 size={18} aria-hidden="true" />}
                  onClick={() => setArchived(false)}
                >
                  {t('category.unarchive')}
                </Button>
                {parentArchived ? (
                  <p className="text-[13px] text-ink-muted">{t('category.parentArchived', { name: parentOfOriginal?.name ?? '' })}</p>
                ) : archivedChildren > 0 ? (
                  <p className="text-[13px] text-ink-muted">{t('category.childrenStayArchived', { count: archivedChildren })}</p>
                ) : null}
              </>
            ) : (
              <>
                <Button variant="danger" block icon={<Archive size={18} aria-hidden="true" />} onClick={() => setArchived(true)}>
                  {t('category.archive')}
                </Button>
                {all.some((c) => c.parentId === original.id && !c.archived) ? (
                  <p className="text-[13px] text-ink-muted">{t('category.archiveWithChildren')}</p>
                ) : null}
              </>
            )
          ) : null}
        </div>
      }
    >
      <form
        noValidate
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        <Field
          label={t('category.name')}
          value={name}
          onChange={(e) => setName(e.target.value)}
          maxLength={NAME_MAX}
          autoComplete="off"
          error={nameError}
          data-autofocus
        />
        <SelectField
          label={t('category.parent')}
          value={parentId ?? ''}
          disabled={hasChildren}
          onChange={(e) => setParentId(e.target.value ? Number(e.target.value) : null)}
        >
          <option value="">{t('category.noParent')}</option>
          {parents.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </SelectField>
        {hasChildren ? <p className="-mt-2 text-[13px] text-ink-muted">{t('category.hasChildren')}</p> : null}
        <fieldset>
          <legend className="mb-1.5 text-[14px] font-medium">{t('category.icon')}</legend>
          <div role="radiogroup" aria-label={t('category.icon')} className="grid grid-cols-6 gap-1.5">
            {ICON_KEYS.map((key) => {
              const checked = key === icon;
              return (
                <button
                  key={key}
                  type="button"
                  role="radio"
                  aria-checked={checked}
                  aria-label={t(`icon.${key}`)}
                  onClick={() => setIcon(key)}
                  className={
                    'inline-flex aspect-square min-h-11 items-center justify-center rounded-xl border ' +
                    (checked ? 'border-accent bg-accent-soft text-accent' : 'border-line bg-surface text-ink-muted')
                  }
                >
                  <CategoryIcon icon={key} size={22} />
                </button>
              );
            })}
          </div>
        </fieldset>
        {mutation.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(categoryErrorKey(mutation.error))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}
