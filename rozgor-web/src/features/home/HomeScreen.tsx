import { Link } from 'react-router';
import { ChevronRight, House, Plus, Users } from 'lucide-react';
import type { MeResponse } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { useShell } from '../../shell/ShellContext';
import { Row, Section } from '../../ui/Section';
import { ROLE_KEY } from '../households/roles';
import { useSelectedHousehold } from '../households/selection';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';

export function HomeScreen({ me }: { me: MeResponse }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { selected, select } = useSelectedHousehold(me.households);
  const others = me.households.filter((h) => h.id !== selected?.id);

  return (
    <>
      <ScreenHeader title={t('home.greeting', { name: me.user.firstName })} showSettings />

      {selected ? (
        <Section title={t('home.current')}>
          <div className="flex items-start gap-3 px-4 pt-4 pb-3">
            <span className="inline-flex size-11 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
              <House size={22} aria-hidden="true" />
            </span>
            <div className="min-w-0">
              <p className="truncate text-[18px] font-semibold">{selected.name}</p>
              <p className="text-[14px] text-ink-muted">
                {t('home.yourRole', { role: t(ROLE_KEY[selected.myRole]) })}
                {' · '}
                <span className="tabular">{t('home.members', { count: selected.memberCount })}</span>
              </p>
            </div>
          </div>
          <Link to={`/households/${selected.id}`} className={rowLink}>
            <Row className="text-link">
              <Users size={20} aria-hidden="true" />
              <span className="flex-1">{t('home.openHousehold')}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        </Section>
      ) : null}

      {others.length > 0 ? (
        <Section title={t('home.switch')}>
          {others.map((h) => (
            <button
              key={h.id}
              type="button"
              className={`w-full text-left ${rowLink}`}
              aria-label={t('home.select', { name: h.name })}
              onClick={() => {
                haptic('selection');
                select(h.id);
              }}
            >
              <Row>
                <span className="min-w-0 flex-1">
                  <span className="block truncate">{h.name}</span>
                  <span className="block text-[13px] text-ink-muted">
                    {t(ROLE_KEY[h.myRole])} · <span className="tabular">{t('home.members', { count: h.memberCount })}</span>
                  </span>
                </span>
              </Row>
            </button>
          ))}
        </Section>
      ) : null}

      <Section>
        <Link to="/households/new" className={rowLink}>
          <Row className="text-link">
            <Plus size={20} aria-hidden="true" />
            <span className="flex-1">{t('home.create')}</span>
          </Row>
        </Link>
      </Section>

      <p className="px-4 text-[14px] text-ink-muted">{t('home.nextPhase')}</p>
    </>
  );
}
