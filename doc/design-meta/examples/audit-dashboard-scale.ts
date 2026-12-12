/** One inclusive lower bound and exclusive upper bound for a scale band. */
export type ActivityScaleRange = {
  minInclusive: number;
  maxExclusive: number | null;
  color: string;
  display: string;
};

/** Scale thresholds are ordered, non-overlapping Fibonacci bands. */
export type ActivityScale = ActivityScaleRange[];

/**
 * First implementation uses a hardcoded seven-band Fibonacci scale.
 * The open final range includes all values from 21 onward.
 */
export const fibonacciActivityScale: ActivityScale = [
  { minInclusive: 0, maxExclusive: 2, color: "muted", display: "▁" },
  { minInclusive: 2, maxExclusive: 3, color: "blue", display: "▂" },
  { minInclusive: 3, maxExclusive: 5, color: "cyan", display: "▃" },
  { minInclusive: 5, maxExclusive: 8, color: "green", display: "▄" },
  { minInclusive: 8, maxExclusive: 13, color: "yellow", display: "▅" },
  { minInclusive: 13, maxExclusive: 21, color: "orange", display: "▆" },
  { minInclusive: 21, maxExclusive: null, color: "red", display: "▇" },
];

/** Select one glyph or a repeated multi-character mark for a scale band. */
export const glyphExamples = {
  blocks: ["▁", "▂", "▃", "▄", "▅", "▆", "▇"],
  dots: ["●", "●●", "●●●", "●●●●", "●●●●●", "●●●●●●", "●●●●●●●"],
  bars: ["▰", "▰▰", "▰▰▰", "▰▰▰▰", "▰▰▰▰▰", "▰▰▰▰▰▰", "▰▰▰▰▰▰▰"],
} as const;
