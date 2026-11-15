import { Link } from 'react-router';
import { Info } from 'lucide-react';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { buttonClass } from '../../ui/buttonClass';
import { Notice } from '../transactions/formParts';

/**
 * The draft is in a currency none of the user's accounts has: the same digits must never be saved
 * in another currency, so the user enters it by hand (choosing an account and its amount).
 */
export function NoAccountInCurrency({ title, currency }: { title: string; currency: string }) {
  const { t } = useT();
  return (
    <>
      <ScreenHeader title={title} back />
      <div className="flex flex-col gap-3">
        <Notice icon={<Info size={18} aria-hidden="true" />}>{t('smart.noCurrency', { currency })}</Notice>
        <Link to="/tx/new?type=expense" replace className={buttonClass('primary', true)}>
          {t('smart.receipt.manual')}
        </Link>
      </div>
    </>
  );
}
