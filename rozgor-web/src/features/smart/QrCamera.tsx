import { useEffect, useRef, useState } from 'react';
import { CameraOff, X } from 'lucide-react';
import { useT } from '../../i18n/context';
import { Button } from '../../ui/Button';
import { barcodeDetector } from './scanner';

/**
 * The browser camera with BarcodeDetector. Mounted only after the user chose to scan, so the
 * permission prompt never comes unasked; every track is stopped on unmount and after a result.
 */
export function QrCamera({ onResult, onCancel, accept }: { onResult: (text: string) => void; onCancel: () => void; accept: (text: string) => boolean }) {
  const { t } = useT();
  const video = useRef<HTMLVideoElement>(null);
  const [failure, setFailure] = useState<'denied' | 'failed' | null>(() => (barcodeDetector() && typeof navigator.mediaDevices?.getUserMedia === 'function' ? null : 'failed'));
  const [other, setOther] = useState(false);
  const done = useRef(onResult);
  const accepts = useRef(accept);
  useEffect(() => {
    done.current = onResult;
    accepts.current = accept;
  });

  useEffect(() => {
    const Detector = barcodeDetector();
    if (!Detector || typeof navigator.mediaDevices?.getUserMedia !== 'function') return;
    const detector = new Detector({ formats: ['qr_code'] });
    let stream: MediaStream | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let stopped = false;
    const stop = () => {
      stopped = true;
      clearTimeout(timer);
      stream?.getTracks().forEach((track) => track.stop());
    };
    navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' }, audio: false }).then(
      (s) => {
        if (stopped) {
          s.getTracks().forEach((track) => track.stop());
          return;
        }
        stream = s;
        const el = video.current;
        if (!el) return;
        el.srcObject = s;
        void Promise.resolve()
          .then(() => el.play())
          .catch(() => undefined);
        const tick = () => {
          if (stopped) return;
          void detector
            .detect(el)
            .then((codes) => {
              const values = codes.map((c) => c.rawValue).filter(Boolean);
              const value = values.find((v) => accepts.current(v));
              if (value && !stopped) {
                stop();
                done.current(value);
                return;
              }
              // Another QR code (a shop's, a payment code): say so briefly and keep looking.
              if (values.length > 0) setOther(true);
              timer = setTimeout(tick, 250);
            })
            .catch(() => {
              timer = setTimeout(tick, 400);
            });
        };
        tick();
      },
      (error: unknown) => setFailure(error instanceof DOMException && error.name === 'NotAllowedError' ? 'denied' : 'failed'),
    );
    return stop;
  }, []);

  if (failure) {
    return (
      <div role="alert" className="flex flex-col items-center gap-3 rounded-2xl bg-surface px-5 py-6 text-center">
        <CameraOff size={28} className="text-ink-muted" aria-hidden="true" />
        <p>{t(failure === 'denied' ? 'smart.camera.denied' : 'smart.camera.failed')}</p>
        <Button variant="secondary" onClick={onCancel}>
          {t('common.close')}
        </Button>
      </div>
    );
  }
  return (
    <div className="relative overflow-hidden rounded-2xl bg-black">
      <video ref={video} className="aspect-square w-full object-cover" playsInline muted aria-label={t('smart.camera.view')} />
      <div className="pointer-events-none absolute inset-[18%] rounded-2xl border-2 border-white/80" aria-hidden="true" />
      <p role="status" className="absolute inset-x-0 bottom-3 px-3 text-center text-[14px] text-white">
        {t(other ? 'smart.camera.notReceipt' : 'smart.camera.hint')}
      </p>
      <button type="button" onClick={onCancel} aria-label={t('common.close')} className="absolute top-2 right-2 inline-flex size-11 items-center justify-center rounded-full bg-black/50 text-white">
        <X size={22} aria-hidden="true" />
      </button>
    </div>
  );
}
