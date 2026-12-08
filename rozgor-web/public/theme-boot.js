/*
 * Roʻzgʻor: this device's colour theme on <html> before the first paint. index.html loads this file
 * synchronously in <head> (the CSP allows no inline script); src/theme/theme.ts owns the choice and
 * takes over once the app runs. Same storage key and values (theme-boot.test.ts checks both).
 * The Telegram Mini App follows Telegram's theme: a Telegram launch is left alone.
 */
(function () {
  try {
    var theme = localStorage.getItem('rozgor.theme');
    if (theme !== 'light' && theme !== 'dark') return;
    var telegram = /(?:^|[#?&])tgWebAppData=[^&]/;
    if (telegram.test(location.hash) || telegram.test(location.search) || sessionStorage.getItem('__telegram__initParams') !== null) return;
    document.documentElement.setAttribute('data-theme', theme);
  } catch {
    // Storage blocked (a private window, an embedded webview): the system's theme until the app runs.
  }
})();
