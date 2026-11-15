import type { Shell } from '../shell/ShellContext';

/**
 * Saving a file the app fetched itself (with the session: cookie in the browser, Bearer in Telegram).
 *
 *  - anchor: a Blob URL on <a download>. Every browser, and Telegram clients that run in a real
 *    browser or a desktop web engine (Telegram Web, Desktop, macOS). The app cannot know whether the
 *    file was actually saved — some desktop webviews ignore the click — so callers only ever say
 *    that the download was started, with a way out if nothing appears.
 *  - share:  the system share sheet with the file (navigator.share with files), where the webview
 *    offers it — on a phone the user picks "Save to Files", a chat, or Excel. WebKit (Telegram for
 *    iOS) refuses share() without a recent tap (NotAllowedError), which a slow fetch uses up; the
 *    caller then keeps the file and offers a button whose tap shares it at once.
 *  - none:   Telegram for iOS / Android webviews ignore downloads, and Telegram's own
 *    WebApp.downloadFile needs a URL Telegram can fetch without our Bearer token, which the contract
 *    does not provide. Inside Telegram the dependable way is the bot sending the file to the chat.
 */
export type SaveMethod = 'anchor' | 'share' | 'none';

/** Telegram platforms whose webview handles <a download> (WebApp.platform values). */
const DOWNLOADING_PLATFORMS = new Set(['tdesktop', 'macos', 'weba', 'webk', 'web', 'unigram']);

interface Env {
  canShareFiles: (file: File) => boolean;
}

const defaultEnv: Env = {
  canShareFiles: (file) => {
    try {
      return typeof navigator !== 'undefined' && typeof navigator.share === 'function' && !!navigator.canShare?.({ files: [file] });
    } catch {
      return false;
    }
  },
};

export function saveMethod(shell: Pick<Shell, 'kind' | 'webApp'>, file: File, env: Env = defaultEnv): SaveMethod {
  if (shell.kind === 'browser') return 'anchor';
  const platform = shell.webApp?.platform ?? 'unknown';
  if (DOWNLOADING_PLATFORMS.has(platform)) return 'anchor';
  return env.canShareFiles(file) ? 'share' : 'none';
}

/**
 * The share sheet with the file. `dismissed`: the user closed it; `needsTap`: the webview refused
 * because no tap preceded the call (call again straight from a click handler — share() is reached
 * synchronously, before any await). Other errors are thrown.
 */
export type ShareResult = 'shared' | 'dismissed' | 'needsTap';

export async function shareFile(file: File): Promise<ShareResult> {
  try {
    await navigator.share({ files: [file], title: file.name });
    return 'shared';
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return 'dismissed';
    if (err instanceof DOMException && err.name === 'NotAllowedError') return 'needsTap';
    throw err;
  }
}

/** Starts a download through <a download>. Whether the file is then saved is up to the browser. */
export function startDownload(file: File): void {
  const url = URL.createObjectURL(file);
  try {
    const a = document.createElement('a');
    a.href = url;
    a.download = file.name;
    a.rel = 'noopener';
    a.style.display = 'none';
    document.body.appendChild(a);
    a.click();
    a.remove();
  } finally {
    // Give the browser a moment to start the download before the URL goes away.
    setTimeout(() => URL.revokeObjectURL(url), 30_000);
  }
}

/** Opens this app's page in the device browser (Telegram shell), or navigates there (browser). */
export function openInBrowser(shell: Pick<Shell, 'webApp'>, url: string): void {
  if (shell.webApp?.openLink) shell.webApp.openLink(url);
  else window.open(url, '_blank', 'noopener');
}
