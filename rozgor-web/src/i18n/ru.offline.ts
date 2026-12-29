/**
 * Russian strings of the offline screens: the page shown instead of balances, the short entry form
 * and the outbox (keys of uzOffline in uz.offline.ts). Lazily loaded with the ru pack (i18n/ru.ts);
 * same placeholders as the Uzbek source.
 */
import type { uzOffline } from './uz.offline';

export const ruOffline: Record<keyof typeof uzOffline, string> = {
  'offline.home.title': 'Нет интернета',
  'offline.home.body': 'Без интернета баланс и история операций не показываются — чтобы устаревшие цифры не сбивали с толку.',
  'offline.home.bodyServer': 'Сбой на сервере или в интернете. Баланс и история операций откроются сами, когда связь восстановится.',
  'offline.home.can': 'Расход или доход можно записать уже сейчас: запись отправится сама, когда связь восстановится.',
  'offline.home.childCan': 'Запишите сейчас, на что вы потратили деньги: запись отправится сама, когда связь восстановится.',
  'offline.home.noSnapshot':
    'Список счетов этой семьи ещё не сохранён на этом устройстве, поэтому без связи записать нельзя. Когда связь восстановится, откройте эту семью один раз.',
  'offline.entry.title': 'Запись без связи',
  'offline.entry.spent': 'Потрачено',
  'offline.entry.received': 'Получено',
  'offline.entry.wallet': 'Какой кошелёк?',
  'offline.entry.for': 'Семья: {name}',
  'offline.entry.hint': 'Запись подождёт в очереди на этом устройстве и отправится один раз, когда связь восстановится.',
  'offline.entry.save': 'Поставить в очередь',
  'offline.outbox.title': 'Записи в очереди',
  'offline.outbox.empty': 'Очередь пуста: всё отправлено.',
  'offline.outbox.queued': 'В очереди',
  'offline.outbox.failed': 'Не отправлено. {reason}',
  'offline.outbox.forbidden': 'У вас нет прав на эту запись.',
  'offline.outbox.conflict': 'Эта запись уже была сохранена с другими данными — второй раз она не запишется. Проверьте в истории.',
  'offline.outbox.toHistory': 'Открыть историю',
  'offline.outbox.dismiss': 'Убрать из списка',
  'offline.outbox.retry': 'Повторить',
  'offline.outbox.delete': 'Удалить',
  'offline.outbox.deleteTitle': 'Удалить запись?',
  'offline.outbox.deleteBody': 'Она ещё не дошла до сервера: если удалить, она пропадёт навсегда.',
  'offline.outbox.sendNow': 'Отправить сейчас',
  'offline.outbox.paused': 'Сеанс завершён: войдите снова, чтобы записи отправились. Они подождут здесь.',
  'offline.outbox.footerOnline': 'Записи отправляются по очереди.',
  'offline.outbox.footerOffline': 'Когда связь восстановится, записи отправятся сами.',
  'offline.outbox.privacy': 'Если вы выйдете из аккаунта, очередь будет удалена с этого устройства.',
  'offline.foreign.title': 'На этом устройстве есть неотправленные записи',
  'offline.foreign.body':
    'Пользователь, который входил на этом устройстве раньше, оставил записи, ещё не дошедшие до сервера: {count}. От вашего имени они отправлены не будут. Когда тот пользователь снова войдёт, записи отправятся.',
  'offline.foreign.keep': 'Сохранить и выйти',
  'offline.foreign.wipe': 'Удалить записи и продолжить',
};
