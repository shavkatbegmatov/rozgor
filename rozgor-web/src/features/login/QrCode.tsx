import { encode } from 'uqr';

/**
 * Lazy-loaded (React.lazy) so the QR encoder never lands in the entry chunk.
 * Always dark-on-white regardless of theme: scanners need the contrast.
 */
export default function QrCode({ value, label, size = 224 }: { value: string; label: string; size?: number }) {
  const { data, size: modules } = encode(value, { ecc: 'M', border: 2 });
  let d = '';
  data.forEach((row, y) => {
    row.forEach((dark, x) => {
      if (dark) d += `M${x} ${y}h1v1h-1z`;
    });
  });
  return (
    <svg
      role="img"
      aria-label={label}
      width={size}
      height={size}
      viewBox={`0 0 ${modules} ${modules}`}
      shapeRendering="crispEdges"
      className="rounded-xl bg-white"
    >
      <rect width={modules} height={modules} fill="#ffffff" />
      <path d={d} fill="#111111" />
    </svg>
  );
}
