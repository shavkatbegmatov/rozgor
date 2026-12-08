/**
 * How the workbench looks on this device: the app's colour theme, row height, scale, grouping (the
 * "Koʻrinish" menu) and the columns — which are shown and in what order (the "Ustunlar" menu). Saved
 * per device. The theme is the whole app's (src/theme, the same choice as in Settings), not a view
 * preference of the workbench.
 */
import { useState } from 'react';
import { ChevronDown, ChevronUp, Columns3, RotateCcw, SlidersHorizontal } from 'lucide-react';
import { useShell } from '../../../shell/ShellContext';
import { THEME_PREFS, setThemePref, useThemePref } from '../../../theme/theme';
import { GROUP_BYS, type GroupBy } from '../model/arrange';
import { COLUMN, DEFAULT_COLUMN_PREFS, isVisible, movableOrder, nudgeColumn, type ColumnId, type ColumnPrefs, type Tier } from '../model/columns';
import { DENSITIES, allowedScales, defaultScale, type Density, type Scale } from '../model/layout';
import type { ExpertT } from '../i18n';
import { Floating } from '../ui/Floating';
import { Btn, Checkbox, Choice, IconButton, labelClass } from '../ui/primitives';

export function ViewMenu({
  t,
  density,
  onDensity,
  scale,
  onScale,
  viewport,
  groupBy,
  onGroupBy,
}: {
  t: ExpertT;
  density: Density;
  onDensity: (d: Density) => void;
  /** The chosen scale (null: by screen). */
  scale: Scale | null;
  onScale: (s: Scale | null) => void;
  viewport: number;
  groupBy: GroupBy;
  onGroupBy: (g: GroupBy) => void;
}) {
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  const scales = allowedScales(viewport);
  const theme = useThemePref();
  // The Telegram Mini App follows Telegram's theme: no choice there.
  const themeChoice = useShell().kind !== 'telegram';
  return (
    <>
      <IconButton ref={setAnchor} label={t('expert.view.label')} aria-haspopup="dialog" aria-expanded={open} active={open} onClick={() => setOpen((o) => !o)}>
        <SlidersHorizontal className="size-4" aria-hidden="true" />
      </IconButton>
      <Floating anchor={anchor} open={open} onClose={() => setOpen(false)} label={t('expert.view.label')} align="end" className="w-[22rem] space-y-4 p-4">
        {themeChoice ? (
          <div>
            <span className={labelClass}>{t('settings.theme')}</span>
            <Choice label={t('settings.theme')} value={theme} onChange={setThemePref} options={THEME_PREFS.map((p) => ({ value: p, label: t(`settings.theme.${p}`) }))} />
          </div>
        ) : null}
        <div>
          <span className={labelClass}>{t('expert.density')}</span>
          <Choice label={t('expert.density')} value={density} onChange={onDensity} options={DENSITIES.map((d) => ({ value: d, label: t(`expert.density.${d}`) }))} />
        </div>
        <div>
          <span className={labelClass}>{t('expert.scale')}</span>
          <Choice
            label={t('expert.scale')}
            value={scale === null ? 'auto' : String(scale)}
            onChange={(v) => onScale(v === 'auto' ? null : (Number(v) as Scale))}
            options={[
              { value: 'auto', label: t('expert.scale.auto', { value: defaultScale(viewport) }) },
              ...scales.map((s) => ({ value: String(s), label: t('expert.scale.value', { value: s }) })),
            ]}
          />
        </div>
        <label className="block">
          <span className={labelClass}>{t('expert.group')}</span>
          <select
            value={groupBy}
            onChange={(e) => onGroupBy(e.target.value as GroupBy)}
            className="h-8 w-full rounded-lg border border-line bg-surface px-2 text-sm text-ink outline-none focus:border-accent"
          >
            {GROUP_BYS.map((g) => (
              <option key={g} value={g}>
                {t(`expert.group.${g}`)}
              </option>
            ))}
          </select>
        </label>
      </Floating>
    </>
  );
}

export function ColumnsMenu({ t, prefs, tier, onChange }: { t: ExpertT; prefs: ColumnPrefs; tier: Tier; onChange: (p: ColumnPrefs) => void }) {
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  const order = movableOrder(prefs);
  const toggle = (id: ColumnId) => onChange({ ...prefs, visible: { ...prefs.visible, [id]: !isVisible(id, prefs, tier) } });
  return (
    <>
      <IconButton ref={setAnchor} label={t('expert.columns')} aria-haspopup="dialog" aria-expanded={open} active={open} onClick={() => setOpen((o) => !o)}>
        <Columns3 className="size-4" aria-hidden="true" />
      </IconButton>
      <Floating anchor={anchor} open={open} onClose={() => setOpen(false)} label={t('expert.columns')} align="end" className="w-72 p-2">
        <ul>
          {order.map((id, i) => {
            const name = t(`expert.col.${id}`);
            return (
              <li key={id} className="group flex items-center gap-2 rounded-lg px-2 py-1 hover:bg-hover">
                <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 py-0.5 text-sm">
                  <Checkbox checked={isVisible(id, prefs, tier)} onChange={() => toggle(id)} disabled={COLUMN[id].fixed} />
                  <span className="truncate">{name}</span>
                </label>
                <IconButton label={t('expert.columns.left', { name })} className="size-6" disabled={i === 0} onClick={() => onChange(nudgeColumn(prefs, id, -1))}>
                  <ChevronUp className="size-3.5" aria-hidden="true" />
                </IconButton>
                <IconButton label={t('expert.columns.right', { name })} className="size-6" disabled={i === order.length - 1} onClick={() => onChange(nudgeColumn(prefs, id, 1))}>
                  <ChevronDown className="size-3.5" aria-hidden="true" />
                </IconButton>
              </li>
            );
          })}
        </ul>
        <div className="mt-1 border-t border-line px-1 pt-2">
          <Btn variant="ghost" size="sm" icon={<RotateCcw className="size-3.5" aria-hidden="true" />} onClick={() => onChange(DEFAULT_COLUMN_PREFS)}>
            {t('expert.columns.reset')}
          </Btn>
        </div>
      </Floating>
    </>
  );
}
