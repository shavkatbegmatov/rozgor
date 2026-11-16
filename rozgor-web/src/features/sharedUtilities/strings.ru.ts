/**
 * Russian strings of xonadonlararo kommunal (keys of uzShared in ./strings). Lazily loaded with the
 * ru pack (i18n/ru.ts); same placeholders as the Uzbek source.
 */
import type { uzShared } from './strings';

export const ruShared: Record<keyof typeof uzShared, string> = {
  // The circle's list
  'su.title': 'Общие коммунальные услуги',
  'su.footer':
    'Семья делится своей коммунальной услугой с кругом — другие могут её оплатить. Показания и счета семьи не видны.',
  'su.empty':
    'Коммунальными услугами пока никто не поделился. Чтобы поделиться: Коммунальные платежи → услуга → «Поделиться с кругом».',
  'su.mine': 'Ваша',
  'su.account': 'Лицевой счёт: …{last4}',
  'su.billingDay': 'День оплаты: {day}-е число каждого месяца',
  'su.expected': 'Примерно {amount}',
  'su.periodPaid': '{month}: оплачено',
  'su.periodUnpaid': '{month}: ещё не оплачено',
  'su.pay': 'Оплатить',
  'su.payFor': '{name}: оплатить',
  'su.status.pending': 'ждёт подтверждения',
  'su.status.confirmed': 'подтверждено',
  'su.status.rejected': 'отклонено',
  'su.payment.by': 'Оплатила: {label}, {status}',
  'su.payment.meta': 'за {month} · {date}',
  'su.payment.author': 'Записал(а): {name}',
  'su.confirm': 'Подтвердить',
  'su.reject': 'Отклонить',
  'su.confirmHint':
    'Если деньги поступили поставщику — подтвердите: счёт за этот месяц будет считаться оплаченным. На ваши счета ничего не записывается.',
  'su.openExpense': 'Открыть расход',
  'su.rejectedHint': 'Отклонено. Если платёж записан по ошибке, удалите расход из истории — запись в круге тоже удалится.',
  'su.pay.title': 'Оплатить коммунальные',
  'su.pay.from': 'От имени какой вашей семьи',
  'su.pay.amount': 'Сумма',
  'su.pay.expectedHint': 'Примерная сумма, рассчитанная приложением владельца услуги: {amount}',
  'su.pay.period': 'Счёт за какой месяц',
  'su.pay.account': 'С какого счёта',
  'su.pay.category': 'Категория',
  'su.pay.categoryNew': 'Помощь родителям (новая категория)',
  'su.pay.paidOn': 'Дата оплаты',
  'su.pay.note': 'Комментарий',
  'su.pay.notePlaceholder': 'Например, через Click',
  'su.pay.privacy':
    'Платёж запишется расходом с вашего счёта. Семья «{label}» видит только сумму, месяц и комментарий и подтверждает его; на их счета ничего не записывается.',
  'su.pay.submit': 'Оплачено',
  'su.pay.noAccounts': 'Нет счёта в валюте {currency}.',
  'su.pay.notFound': 'Услуга не найдена или ею больше не делятся.',
  'su.pay.nobody': 'Чтобы оплатить эту услугу, в круге должна быть другая ваша семья.',
  'su.service.title': 'Поделиться с кругом',
  'su.service.footer':
    'Участники круга видят только название услуги, название объекта, последние 4 знака лицевого счёта, день оплаты и то, оплачен ли этот месяц. Показания, тариф и другие услуги не видны.',
  'su.service.share': 'Поделиться с кругом «{circle}»',
  'su.service.shareHint': 'В круге будет видна как услуга семьи «{label}»',
  'su.service.archivedCircle': 'Круг в архиве',
  'su.err.generic': 'Не удалось сохранить. Попробуйте ещё раз.',
  'su.err.decided': 'Этот платёж уже рассмотрен — список обновлён.',
  'su.err.gone': 'Не найдено: доступ к услуге закрыт или платёж удалён.',
  'su.err.forbidden': 'У вас нет на это прав.',
  'su.err.pending': 'По этой услуге у вас слишком много платежей, ожидающих подтверждения (5). Сначала дождитесь решения по ним.',
  'su.err.sharedLimit': 'С одним кругом можно поделиться не больше чем 20 услугами.',
  'su.err.currency': 'Валюта счёта отличается от валюты услуги.',
  'su.err.archived': 'Круг или услуга в архиве.',
  'su.err.amount': 'Введите правильную сумму.',
  'su.err.account': 'Выберите счёт.',
  'su.err.future': 'Дата не может быть в будущем.',
  'su.err.period': 'Оплатить можно только этот или прошлый месяц.',
};
