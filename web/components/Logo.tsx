export function Logo({ size = 26 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true">
      <rect width="32" height="32" rx="9" fill="#121720" />
      <g fill="none" stroke="#f5b83d" strokeWidth="1.6" strokeLinecap="round" opacity="0.55">
        <path d="M9 11 L16 7 L23 11 M9 11 L12 21 L20 21 L23 11 M16 7 L16 15 M12 21 L16 15 L20 21" />
      </g>
      <circle cx="16" cy="7" r="2.6" fill="#f5b83d" />
      <circle cx="9" cy="11" r="2.4" fill="#f08a5d" />
      <circle cx="23" cy="11" r="2.4" fill="#3ec7b6" />
      <circle cx="12" cy="21" r="2.4" fill="#b48cff" />
      <circle cx="20" cy="21" r="2.4" fill="#f08a5d" />
      <circle cx="16" cy="15" r="2" fill="#e8edf4" />
    </svg>
  );
}
