// The ship of logo.png as a drawing: its navy parts must stay visible on a dark background.
export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="52 0 266 324" className={className} aria-hidden="true">
      <g fill="none" stroke="var(--brand)" strokeWidth="16" strokeLinejoin="round">
        <path d="M125 76l25 14v28l-25 14-25-14V90zM221 17l25 14v28l-25 14-25-14V31zM150 92l46-27M125 132v26" />
      </g>
      <g fill="var(--hull)" stroke="var(--hull)" strokeWidth="6" strokeLinejoin="round">
        <path d="M86 185l121-72 60 32v24l-10 3v-26l-44-17v56L86 231z" />
        <path d="M67 256l211-72 26 14-60 113-19-1-60-16-64-3-14-6z" />
      </g>
      <path d="M95 262l176-58-33 87-33-3-35-11-60-3z" fill="var(--brand)" />
      <path d="M101 194l95-57v15l-95 53z" fill="var(--signal)" />
    </svg>
  )
}
