import type { TelegramWebApp } from '../../shell/telegram-types';

/**
 * Which QR scanner this client has. Nothing here asks for the camera: that happens only after the
 * user taps "scan" (QrCamera mounts and calls getUserMedia then).
 *   telegram — the Mini App's native scanner (Bot API 6.4+)
 *   camera   — the browser camera with BarcodeDetector (Chrome / Android, some others)
 *   none     — only pasting the receipt link
 */
export type ScannerKind = 'telegram' | 'camera' | 'none';

interface BarcodeLike {
  rawValue: string;
}
export interface BarcodeDetectorLike {
  detect(source: CanvasImageSource): Promise<BarcodeLike[]>;
}
type DetectorCtor = new (options: { formats: string[] }) => BarcodeDetectorLike;

export function barcodeDetector(): DetectorCtor | null {
  const ctor = (globalThis as { BarcodeDetector?: DetectorCtor }).BarcodeDetector;
  return typeof ctor === 'function' ? ctor : null;
}

export function scannerKind(webApp: TelegramWebApp | null, nav: Navigator | undefined = typeof navigator === 'undefined' ? undefined : navigator): ScannerKind {
  if (webApp?.showScanQrPopup && webApp.isVersionAtLeast('6.4')) return 'telegram';
  if (barcodeDetector() && typeof nav?.mediaDevices?.getUserMedia === 'function') return 'camera';
  return 'none';
}
