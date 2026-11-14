/** Identical to the static splash in index.html, so React taking over causes no visual jump. */
export function Splash() {
  return (
    <div className="splash" aria-hidden="true">
      <svg className="splash-mark" viewBox="0 0 64 64" role="presentation">
        <rect width="64" height="64" rx="16" fill="#1f6b58" />
        <path
          d="M16 33 32 19l16 14v14a3 3 0 0 1-3 3H19a3 3 0 0 1-3-3V33Z"
          fill="none"
          stroke="#fff"
          strokeWidth="4"
          strokeLinejoin="round"
        />
        <path d="M27 50V39h10v11" fill="none" stroke="#fff" strokeWidth="4" strokeLinejoin="round" />
      </svg>
    </div>
  );
}
