import { describe, expect, it } from 'vitest';
import { detectLaunch, TELEGRAM_SESSION_KEY } from './detect';

const initData = 'query_id=AAE&user=%7B%22id%22%3A1%7D&auth_date=1700000000&hash=abc';
const encoded = encodeURIComponent(initData);

function storage(values: Record<string, string> = {}) {
  return { getItem: (k: string) => values[k] ?? null };
}

describe('detectLaunch', () => {
  it('is the browser shell without any Telegram signal', () => {
    expect(detectLaunch({ hash: '', search: '' }, storage())).toEqual({ shell: 'browser', initData: null });
  });

  it('reads tgWebAppData from the URL hash and decodes it once', () => {
    const launch = detectLaunch(
      { hash: `#tgWebAppData=${encoded}&tgWebAppVersion=8.0&tgWebAppPlatform=ios`, search: '' },
      storage(),
    );
    expect(launch).toEqual({ shell: 'telegram', initData });
  });

  it('falls back to the query string', () => {
    expect(detectLaunch({ hash: '', search: `?tgWebAppData=${encoded}` }, storage()).shell).toBe('telegram');
  });

  it('survives a reload via the SDK sessionStorage entry', () => {
    const stored = JSON.stringify({ tgWebAppData: initData, tgWebAppVersion: '8.0' });
    const launch = detectLaunch({ hash: '#/settings', search: '' }, storage({ [TELEGRAM_SESSION_KEY]: stored }));
    expect(launch).toEqual({ shell: 'telegram', initData });
  });

  it('ignores unrelated hash content, malformed storage and blocked storage', () => {
    expect(detectLaunch({ hash: '#section-2', search: '' }, storage()).shell).toBe('browser');
    expect(detectLaunch({ hash: '', search: '' }, storage({ [TELEGRAM_SESSION_KEY]: '{oops' })).shell).toBe('browser');
    expect(detectLaunch({ hash: '', search: '' }, storage({ [TELEGRAM_SESSION_KEY]: '{"tgWebAppData":""}' })).shell).toBe(
      'browser',
    );
    const throwing = {
      getItem: () => {
        throw new Error('SecurityError');
      },
    };
    expect(detectLaunch({ hash: '', search: '' }, throwing).shell).toBe('browser');
    expect(detectLaunch({ hash: '', search: '' }, null).shell).toBe('browser');
  });
});
