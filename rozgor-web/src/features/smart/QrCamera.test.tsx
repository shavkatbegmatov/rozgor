import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { uz } from '../../i18n/uz';
import { receiptSample } from '../../api/mockSmart';
import { looksLikeReceiptLink } from '../../lib/receipt';
import { QrCamera } from './QrCamera';
import '../../i18n/smart';

afterEach(() => {
  delete (globalThis as { BarcodeDetector?: unknown }).BarcodeDetector;
});

describe('the browser camera scanner', () => {
  it('keeps scanning past other QR codes (with a brief hint) until a receipt link, then stops the camera', async () => {
    const reads = [[{ rawValue: 'https://example.com/pay' }], [], [{ rawValue: receiptSample(2) }]];
    (globalThis as { BarcodeDetector?: unknown }).BarcodeDetector = class {
      detect() {
        return Promise.resolve(reads.shift() ?? []);
      }
    };
    const stop = vi.fn();
    Object.defineProperty(navigator, 'mediaDevices', {
      value: { getUserMedia: vi.fn(() => Promise.resolve({ getTracks: () => [{ stop }] })) },
      configurable: true,
    });
    const onResult = vi.fn();
    render(<QrCamera accept={looksLikeReceiptLink} onResult={onResult} onCancel={() => {}} />);
    expect(await screen.findByText(uz['smart.camera.notReceipt'])).toBeInTheDocument();
    await waitFor(() => expect(onResult).toHaveBeenCalledWith(receiptSample(2)), { timeout: 3000 });
    expect(onResult).toHaveBeenCalledTimes(1);
    expect(stop).toHaveBeenCalled();
  });

  it('without BarcodeDetector it says so and asks for nothing', () => {
    const getUserMedia = vi.fn();
    Object.defineProperty(navigator, 'mediaDevices', { value: { getUserMedia }, configurable: true });
    render(<QrCamera accept={() => true} onResult={() => {}} onCancel={() => {}} />);
    expect(screen.getByText(uz['smart.camera.failed'])).toBeInTheDocument();
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it('the client-side link check matches the server: exact host, /check or /epi, all four parameters', () => {
    expect(looksLikeReceiptLink(receiptSample(1))).toBe(true);
    expect(looksLikeReceiptLink(receiptSample(3))).toBe(true);
    expect(looksLikeReceiptLink('https://x.ofd.soliq.uz/check?t=A&r=1&c=20230104121801&s=1')).toBe(false);
    expect(looksLikeReceiptLink('https://ofd.soliq.uz/check?t=A&r=1&c=20230104121801')).toBe(false);
    expect(looksLikeReceiptLink('https://ofd.soliq.uz:8443/check?t=A&r=1&c=20230104121801&s=1')).toBe(false);
  });
});
