/**
 * Russian strings of «Oilaviy xarid roʻyxati» (keys of uzShop in ./strings). Lazily loaded with the
 * ru pack (i18n/ru.ts); same placeholders as the Uzbek source.
 */
import type { uzShop } from './strings';

export const ruShop: Record<keyof typeof uzShop, string> = {
  'shop.title': 'Список покупок',
  'shop.shared': 'Список общий для всей семьи: всем видно, кто что добавил и кто купил.',
  'shop.readOnly': 'Вы можете только просматривать список.',

  'shop.add.label': 'Добавить в список',
  'shop.add.placeholder': 'Что купить? Например: хлеб, молоко, яйца',
  'shop.add.submit': 'Добавить',
  'shop.add.hint': 'Несколько позиций — через запятую или каждую с новой строки.',
  'shop.add.existed': 'Уже было в списке: {titles}',
  'shop.add.err.tooMany': 'За раз можно добавить не больше 50 позиций, а у вас {count}.',
  'shop.add.err.tooLong': '«{title}» — слишком длинно: не больше 80 символов.',
  'shop.add.err.invalid': 'В «{title}» есть недопустимый символ.',
  'shop.add.err.limit': 'В списке может быть не больше 200 позиций. Запишите или уберите купленное.',
  'shop.frequent': 'Часто покупают',
  'shop.frequent.add': 'Добавить в список: {title}',

  'shop.open': 'Купить',
  'shop.bought': 'Куплено',
  'shop.addedBy': 'Добавил(а) {name}',
  'shop.boughtBy': 'Купил(а) {name}',
  'shop.rename': 'Переименовать: {title}',
  'shop.renameLabel': 'Новое название',
  'shop.delete': 'Удалить: {title}',
  'shop.empty.title': 'Список пуст',
  'shop.empty.body': 'Запишите, что нужно купить, — вся семья увидит этот список и будет отмечать купленное прямо в магазине.',
  'shop.empty.readOnly': 'Пока ничего покупать не нужно.',
  'shop.allBought': 'Всё куплено.',
  'shop.err.titleRequired': 'Введите название.',
  'shop.err.titleTooLong': 'Название — не больше 80 символов.',
  'shop.err.titleInvalid': 'В названии есть недопустимый символ.',
  'shop.err.duplicate': 'Такая позиция уже есть в списке.',
  'shop.err.gone': 'Этой позиции уже нет в списке: её записал, убрал или удалил другой участник.',

  'shop.record.open': 'Записать как расход · {count}',
  'shop.clear.open': 'Убрать без записи',
  'shop.clear.title': 'Убрать купленное без записи расхода?',
  'shop.clear.body':
    'Купленные позиции ({count}) уйдут из списка, расход не запишется. Так стоит сделать, если покупка уже записана иначе (SMS банка, чек) или за неё заплатил кто-то другой.',
  'shop.clear.confirm': 'Убрать',
  'shop.clear.done': 'Купленное убрано из списка.',
  'shop.clear.changed': 'Список тем временем изменился и обновлён. Проверьте и попробуйте ещё раз.',

  'shop.record.title': 'Записать как расход',
  'shop.record.items': 'Что куплено',
  'shop.record.itemsHint': 'Нажмите на то, что не входит в этот расход, чтобы убрать.',
  'shop.record.itemsRequired': 'Выберите хотя бы одну позицию.',
  'shop.record.amount': 'Сколько заплатили',
  'shop.record.noAccounts': 'Нет активных счетов: сначала добавьте счёт.',
  'shop.record.submit': 'Записать',
  'shop.record.changed':
    'Список тем временем изменился: {count} {count:позицию|позиции|позиций} записал, убрал или удалил другой участник. Они убраны — проверьте и запишите снова.',
  'shop.record.allGone': 'Все эти позиции уже записал или убрал другой участник. Закройте окно.',
  'shop.record.done': 'Расход записан: {amount}.',
  'shop.record.openTx': 'Открыть операцию',
};
