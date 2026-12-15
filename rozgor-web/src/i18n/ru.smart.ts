/**
 * Russian strings of smart entry: a draft from a bank message or a receipt QR code (keys of uzSmart
 * in uz.smart.ts). Lazily loaded with the ru pack (i18n/ru.ts); same placeholders as the Uzbek source.
 */
import type { uzSmart } from './uz.smart';

export const ruSmart: Record<keyof typeof uzSmart, string> = {
  'smart.noCurrency': 'У вас нет счёта в валюте {currency}. Ту же сумму нельзя записать в другой валюте — введите операцию вручную.',
  'smart.bank.title': 'Из сообщения банка',
  'smart.bank.label': 'Текст сообщения банка',
  'smart.bank.placeholder': 'Скопируйте SMS или сообщение из бота банка и вставьте сюда',
  'smart.bank.privacy': 'Текст отправляется только для разбора и нигде не сохраняется.',
  'smart.bank.paste': 'Вставить',
  'smart.bank.parse': 'Разобрать',
  'smart.bank.unrecognized':
    'Не удалось распознать это сообщение — такой формат банка нам пока незнаком. Ничего не потеряно: введите сумму в форму ниже сами.',
  'smart.bank.showText': 'Показать текст сообщения',
  'smart.bank.editText': 'Исправить текст и проверить снова',
  'smart.bank.already': 'Операция по этому сообщению уже записана — второй раз она не запишется.',
  'smart.bank.another': 'Другое сообщение',
  'smart.bank.cardHint': 'Карта в сообщении: •••• {last4}. Выберите, к какому счёту она относится.',
  'smart.bank.balanceMore': 'Остаток в банке на {amount} больше, чем в Roʻzgʻor.',
  'smart.bank.balanceLess': 'Остаток в банке на {amount} меньше, чем в Roʻzgʻor.',
  'smart.bank.openAccount': 'Перейти к счёту',
  'smart.bank.conflictRecorded': 'Операция по этому сообщению уже записана, но с другими данными. Откройте её и при необходимости исправьте там.',
  'smart.bank.conflictNew': 'Раньше это сообщение было записано иначе. Если сохранить сейчас, оно запишется как новая операция.',
  'smart.bank.uploadPdf': 'Загрузить PDF-чек',
  'smart.bank.pdfPrivacy': 'PDF-файл отправляется только для разбора и не сохраняется на сервере (до 2 МБ).',
  'smart.bank.pdfTooLarge': 'PDF-файл слишком большой (не более 2 МБ).',
  'smart.bank.pdfUnrecognized':
    'Не удалось прочитать этот PDF-чек (защищён паролем, скан или незнакомый формат). Введите сумму в форму ниже вручную.',
  'smart.bank.possibleDuplicate':
    'Внимание: в системе уже есть похожая операция на эту сумму и время. Проверьте перед сохранением, чтобы не создать дубликат.',

  'smart.receipt.title': 'Сканировать чек',
  'smart.receipt.scan': 'Сканировать QR-код',
  'smart.receipt.camera': 'Сканировать камерой',
  'smart.receipt.scanText': 'Поместите QR-код с чека в рамку',
  'smart.receipt.noScanner': 'На этом устройстве нет сканера. Вставьте ссылку с чека ниже.',
  'smart.receipt.pasteTitle': 'Вставить ссылку',
  'smart.receipt.link': 'Ссылка на чек',
  'smart.receipt.linkHint': 'Ссылка ofd.soliq.uz из QR-кода',
  'smart.receipt.check': 'Проверить',
  'smart.receipt.unrecognized': 'Это не похоже на ссылку налогового чека. Отсканируйте QR-код с чека ещё раз или введите расход вручную.',
  'smart.receipt.manual': 'Ввести вручную',
  'smart.receipt.found': 'Чек: {date}. В QR-коде нет суммы — введите её, глядя на чек.',
  'smart.receipt.open': 'Открыть чек на сайте налоговой',
  'smart.receipt.duplicate': 'Этот чек уже записан — один чек записывается только один раз.',
  'smart.receipt.duplicateHidden': 'Этот чек уже записал кто-то в семье — один чек записывается только один раз.',
  'smart.receipt.another': 'Другой чек',
  'smart.receipt.fetch': 'Взять сумму и товары из чека',
  'smart.receipt.fetchHint': 'Данные чека берутся из налоговой системы. Ничего не записывается само — вы проверите перед сохранением.',
  'smart.receipt.fetched': 'Чек: {date}, {shop}. Сумма взята из чека — проверьте и сохраните.',
  'smart.receipt.fetchedNoShop': 'Чек: {date}. Сумма взята из чека — проверьте и сохраните.',
  'smart.receipt.fetchFailed': 'Не удалось получить данные чека из налоговой системы. Введите сумму по чеку сами.',
  'smart.receipt.fetchBusy': 'Слишком много запросов. Попробуйте чуть позже или введите сумму сами.',
  'smart.receipt.items': 'Товары в чеке ({count})',
  'smart.receipt.itemsSaved': 'Товары сохранятся вместе с операцией (если сумма отличается от чека не больше чем на 1%).',
  'smart.receipt.itemsMismatch':
    'Сумма товаров ({items}) отличается от итога чека ({total}) — они не сохранятся, будет записана только сумма.',
  'smart.receipt.itemPrice': '{quantity} × {price}',
  'smart.receipt.itemDiscount': 'скидка {amount}',

  'smart.camera.view': 'Камера',
  'smart.camera.hint': 'Поместите QR-код в рамку',
  'smart.camera.notReceipt': 'Это не QR-код чека. Найдите на чеке налоговый QR-код и поместите его в рамку.',
  'smart.camera.denied': 'Доступ к камере не разрешён. Можно вставить ссылку с чека ниже.',
  'smart.camera.failed': 'Не удалось открыть камеру. Вставьте ссылку с чека ниже.',
};
