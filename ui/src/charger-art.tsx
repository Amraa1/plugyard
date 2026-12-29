// Isometric charging pedestal on the local workspace grid.
export function ChargerArt() {
  return (
    <svg aria-hidden="true" viewBox="0 0 420 224" className="w-full max-w-[420px]" fill="none"
      strokeLinejoin="round" strokeLinecap="round">
      <defs>
        <pattern id="grid" width="48" height="24" patternUnits="userSpaceOnUse">
          <path d="M0 0 48 24M0 24 48 0" stroke="var(--primary)" strokeWidth=".65" />
          <circle cx="24" cy="12" r="1.8" fill="var(--primary)" />
        </pattern>
        <radialGradient id="fade">
          <stop stopColor="white" />
          <stop offset="1" stopColor="white" stopOpacity="0" />
        </radialGradient>
        <mask id="ground"><ellipse cx="210" cy="150" rx="210" ry="75" fill="url(#fade)" /></mask>
      </defs>
      <path d="M0 70H420V224H0Z" fill="url(#grid)" opacity=".35" mask="url(#ground)" />
      <g stroke="var(--primary)" strokeWidth="1.6">
        <path d="m108 162 96-48 96 48-96 48z" fill="var(--tint)" strokeDasharray="3 5" />
        <path d="M147 153v9l57 29 57-29v-9" fill="var(--shade)" />
        <path d="m147 153 57-29 57 29-57 29z" fill="var(--muted)" />
        <path d="M171 42 201 27 245 49 215 64Z" fill="#82efb4" />
        <path d="M215 64 245 49V147L215 162Z" fill="var(--shade)" />
        <path d="M171 42 215 64V162L171 140Z" fill="var(--background)" />
        <path d="M178 59 208 74V99L178 84Z" fill="#103a2e" />
        <path d="m183 69 5 6-5 2m9 4 9 4" stroke="#82efb4" strokeWidth="2.5" />
        <path d="m188 115 9-8-2 10 6 3-11 10 2-13z" fill="var(--primary)" />
        <path d="m224 78 12-6m-12 12 12-6m-12 12 12-6" />
        <path d="M231 106v24c0 44 48 41 48 0V97c0-19-13-22-20-12l-15 20"
          stroke="var(--foreground)" strokeWidth="4" />
        <path d="m235 105 10-12 9 7-10 12z" fill="#82efb4" />
        <path d="M142 78h12m-6-6v12m120-46h9m-4-5v10M300 119h9m-4-5v10" />
      </g>
    </svg>
  )
}
