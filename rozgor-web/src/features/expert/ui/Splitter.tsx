/**
 * The handle between two regions: drag it, or focus it and use the arrow keys (Home/End: the limits,
 * double-click or Enter: the default). Values are unscaled px; the drag converts screen px back.
 */
import { useRef } from 'react';
import { cx } from './cx';

export function Splitter({
  label,
  value,
  min,
  max,
  defaultValue,
  onChange,
  edge,
  scale,
}: {
  label: string;
  value: number;
  min: number;
  max: number;
  defaultValue: number;
  onChange: (value: number) => void;
  /** Which side of the handle the resized region is on. */
  edge: 'left' | 'right';
  scale: number;
}) {
  const drag = useRef<{ x: number; start: number } | null>(null);
  const clamp = (v: number) => Math.round(Math.min(max, Math.max(min, v)));
  const sign = edge === 'left' ? 1 : -1;
  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      tabIndex={0}
      className="group relative z-10 -mx-1 w-2 shrink-0 cursor-col-resize touch-none outline-none"
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId);
        drag.current = { x: e.clientX, start: value };
      }}
      onPointerMove={(e) => {
        if (!drag.current) return;
        onChange(clamp(drag.current.start + (sign * (e.clientX - drag.current.x) * 100) / scale));
      }}
      onPointerUp={() => {
        drag.current = null;
      }}
      onPointerCancel={() => {
        drag.current = null;
      }}
      onDoubleClick={() => onChange(defaultValue)}
      onKeyDown={(e) => {
        const step = e.shiftKey ? 64 : 16;
        let next: number | null = null;
        if (e.key === 'ArrowLeft') next = value - sign * step;
        else if (e.key === 'ArrowRight') next = value + sign * step;
        else if (e.key === 'Home') next = min;
        else if (e.key === 'End') next = max;
        else if (e.key === 'Enter') next = defaultValue;
        if (next === null) return;
        e.preventDefault();
        onChange(clamp(next));
      }}
    >
      <span
        aria-hidden="true"
        className={cx(
          'absolute inset-y-0 left-1/2 w-px -translate-x-1/2 bg-line transition-colors',
          'group-hover:w-0.5 group-hover:bg-accent group-focus-visible:w-0.5 group-focus-visible:bg-accent',
        )}
      />
    </div>
  );
}
