/** The BadgARR mark: a badge list on a purple disc. */
export function Logo({ size = 30 }: { size?: number }) {
  return (
    <svg viewBox="0 0 200 200" width={size} height={size} role="img" aria-label="BadgARR">
      <circle cx="100" cy="100" r="96" fill="#7C5CFF" />
      <path d="M62 84 A38 38 0 0 1 138 84 Z" fill="#FFFFFF" />
      <rect x="95" y="39" width="10" height="9" rx="2" fill="#FFFFFF" />
      <path d="M125 40.7 A50 50 0 0 1 143.3 59" fill="none" stroke="#FFFFFF" strokeWidth="7" strokeLinecap="round" opacity="0.6" />
      <path d="M132 28.6 A64 64 0 0 1 155.4 52" fill="none" stroke="#FFFFFF" strokeWidth="7" strokeLinecap="round" opacity="0.3" />
      <rect x="58" y="92" width="84" height="20" rx="10" fill="#FFFFFF" />
      <rect x="58" y="118" width="84" height="20" rx="10" fill="#FFFFFF" />
      <rect x="58" y="144" width="84" height="20" rx="10" fill="#FFFFFF" />
      <circle cx="70" cy="102" r="4" fill="#7C5CFF" />
      <circle cx="70" cy="128" r="4" fill="#7C5CFF" />
      <circle cx="70" cy="154" r="4" fill="#7C5CFF" />
      <rect x="81" y="99" width="46" height="6" rx="3" fill="#7C5CFF" />
      <rect x="81" y="125" width="30" height="6" rx="3" fill="#7C5CFF" />
      <rect x="81" y="151" width="50" height="6" rx="3" fill="#7C5CFF" />
    </svg>
  );
}

export function Wordmark({ size = 30 }: { size?: number }) {
  return (
    <>
      <Logo size={size} />
      <span>
        badg<b>arr</b>
      </span>
    </>
  );
}
