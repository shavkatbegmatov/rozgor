import type { TelegramWebApp } from './telegram-types';

export const TELEGRAM_SDK_URL = 'https://telegram.org/js/telegram-web-app.js';

/**
 * Injects Telegram's SDK and resolves with Telegram.WebApp. Only ever called in the Telegram shell.
 * Rejects after `timeoutMs` so a blocked/slow telegram.org never leaves the user on the splash.
 */
export function loadTelegramSdk(timeoutMs = 6000, doc: Document = document): Promise<TelegramWebApp> {
  const existing = window.Telegram?.WebApp;
  if (existing) return Promise.resolve(existing);

  return new Promise((resolve, reject) => {
    const script = doc.createElement('script');
    let settled = false;
    const finish = (error?: Error) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      const webApp = window.Telegram?.WebApp;
      if (!error && webApp) resolve(webApp);
      else reject(error ?? new Error('Telegram SDK loaded without Telegram.WebApp'));
    };
    const timer = window.setTimeout(() => finish(new Error('Telegram SDK timed out')), timeoutMs);
    script.src = TELEGRAM_SDK_URL;
    script.async = true;
    script.onload = () => finish();
    script.onerror = () => finish(new Error('Telegram SDK failed to load'));
    doc.head.appendChild(script);
  });
}
