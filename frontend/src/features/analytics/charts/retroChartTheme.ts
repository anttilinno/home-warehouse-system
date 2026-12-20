import { useMediaQuery } from "@/lib/useMediaQuery";

// Sketch 009 — the SINGLE source of truth for the retro chart marks.
//
// Every chart mark (bar, area, donut slice, line marker) is a flat pastel FILL
// + 2px INK STROKE (#26262e), NO shadows on marks, square caps, NO recharts
// gradients. Lines get a thick pastel stroke + a thin ink overstroke; data
// points are square ink-stroked markers. Axis/value labels are IBM Plex Mono
// with tabular-nums. Silkscreen is panel TITLES ONLY (the Window owns those) —
// never axis labels or in-chart text.
//
// These constants are the ONLY place the sketch-009 marks are defined; every
// chart reads them so the look stays 1:1 with the mockup.

/** Ordered categorical series palette (locked, sketch 009). Each is a pastel
 * fill paired with its deep companion for any colored value text on white. */
export interface SeriesColor {
  /** Pastel fill — the recharts <Bar fill> / <Cell fill> / area fill. */
  fill: string;
  /** Deep companion for colored value text on white/cream (AA ≥4.5:1). */
  deep: string;
  /** Second lap of the palette: the same pastel striped with its deep
   * companion, so a 6th-10th category stays distinguishable. */
  hatched?: boolean;
}

export const SERIES: readonly SeriesColor[] = [
  { fill: "#b8d8e8", deep: "#19526f" }, // series-1 blue   (titlebar-blue / accent-blue-deep)
  { fill: "#f4b8c4", deep: "#a8334f" }, // series-2 pink   (titlebar-pink / accent-pink-deep)
  { fill: "#b8e0c8", deep: "#1e6b43" }, // series-3 mint   (titlebar-mint / accent-mint-deep)
  { fill: "#f6e3a8", deep: "#7a5a12" }, // series-4 butter (titlebar-butter / warn-deep)
  { fill: "#e7ddca", deep: "#5b5b66" }, // series-5 sand   (overflow only / fg-muted)
] as const;

/** Walk the ordered palette; categories 6-10 repeat it HATCHED (fill striped
 * with its deep companion) so 7 conditions/statuses never share a look; the
 * 11th+ falls back to series-5 (sand). */
export function seriesAt(i: number): SeriesColor {
  if (i < SERIES.length) return SERIES[i];
  if (i < SERIES.length * 2)
    return { ...SERIES[i - SERIES.length], hatched: true };
  return SERIES[SERIES.length - 1];
}

const HATCH_PX = 6;
const STRIPE_PX = 2;

/** SVG fill for series `i`: the pastel, or the hatch <pattern> rendered by
 * <SeriesHatchDefs id={patternId}> in the same chart. */
export function seriesFill(i: number, patternId: string): string {
  return seriesAt(i).hatched ? `url(#${patternId}-${i})` : seriesAt(i).fill;
}

/** Legend swatch background matching the mark (same stripe geometry). */
export function seriesSwatchStyle(i: number) {
  const { fill, deep, hatched } = seriesAt(i);
  return {
    background: hatched
      ? `repeating-linear-gradient(45deg, ${deep} 0 ${STRIPE_PX}px, ${fill} ${STRIPE_PX}px ${HATCH_PX}px)`
      : fill,
  };
}

export const HATCH_GEOMETRY = { size: HATCH_PX, stripe: STRIPE_PX } as const;

/** Named single-series accents (single-series charts take the title-bar accent). */
export const SERIES_BLUE = SERIES[0];
export const SERIES_PINK = SERIES[1];
export const SERIES_MINT = SERIES[2];
export const SERIES_BUTTER = SERIES[3];

/** Every mark carries a 2px ink stroke. */
export const STROKE_WIDTH = 2;

// Dark Mode P3 — the mark colors (ink stroke, grid rule, muted ticks) flip
// between themes, so they're no longer module constants. Each chart reads them
// from useChartColors() and feeds them to these builders; the look stays 1:1
// with sketch-009 in light mode and inverts cleanly in dark. SERIES fills stay
// fixed pastels in both themes (same logic as the titlebars).

/** Shared mark props — spread onto every <Bar>/<Area>/<Cell>/marker. NO radius
 * (square caps), NO gradient defs. `ink` = the current `--chart-ink`. */
export function markProps(ink: string) {
  return { stroke: ink, strokeWidth: STROKE_WIDTH } as const;
}

/** recharts axisLine props — a 2px ink baseline. */
export function axisLineProps(ink: string) {
  return { stroke: ink, strokeWidth: STROKE_WIDTH } as const;
}

/** Axis tick label style: IBM Plex Mono, tabular-nums, muted fill. */
export function axisTickStyle(muted: string) {
  return {
    fontFamily: "var(--font-mono)",
    fontVariantNumeric: "tabular-nums" as const,
    fontSize: 10,
    fill: muted,
  };
}

/** Value label style: IBM Plex Mono, tabular-nums, ink fill (≥6px heavier). */
export function valueLabelStyle(ink: string) {
  return {
    fontFamily: "var(--font-mono)",
    fontVariantNumeric: "tabular-nums" as const,
    fontSize: 12,
    fontWeight: 600,
    fill: ink,
  };
}

/** Category (Plex Sans 12px) axis-label style for categorical axes. */
export function categoryLabelStyle(ink: string) {
  return {
    fontFamily: "var(--font-body)",
    fontSize: 12,
    fontWeight: 600,
    fill: ink,
  };
}

/** Props for the recharts <CartesianGrid> so the rule matches the table sand. */
export function gridProps(grid: string) {
  return { stroke: grid, strokeWidth: 1 } as const;
}

// Horizontal bar charts (category / location / borrowers): every category gets
// its own row (recharts otherwise skips y ticks that don't fit the fixed
// height), and the right margin is a gutter sized to the longest value label so
// "€18,940.00" is never clipped at the panel edge.
const BAR_ROW_PX = 28;
const BAR_CHROME_PX = 48; // x-axis ticks + top/bottom margins
const MIN_BAR_HEIGHT = 220;
const VALUE_CHAR_PX = 7.5; // 12px Plex Mono ≈ 0.6em per glyph
const VALUE_GUTTER_PAD = 12; // LabelList offset + breathing room

const LABEL_CHAR_PX = 7.8; // 12px Plex Sans semibold, average glyph
const NARROW_AXIS_SCALE = 0.7; // phones: give the bars + gutter more room

export function barChartLayout(
  valueLabels: readonly string[],
  yAxisWidth: number,
  narrow = false,
) {
  const longest = Math.max(0, ...valueLabels.map((l) => l.length));
  const yWidth = Math.round(
    narrow ? yAxisWidth * NARROW_AXIS_SCALE : yAxisWidth,
  );
  return {
    yWidth,
    /** truncateLabel budget that fits yWidth. */
    maxChars: Math.floor(yWidth / LABEL_CHAR_PX),
    height: Math.max(
      MIN_BAR_HEIGHT,
      valueLabels.length * BAR_ROW_PX + BAR_CHROME_PX,
    ),
    margin: {
      top: 8,
      right: Math.ceil(longest * VALUE_CHAR_PX) + VALUE_GUTTER_PAD,
      bottom: 8,
      left: 8,
    },
  };
}

/** barChartLayout that narrows the category axis below the sm breakpoint. */
export function useBarChartLayout(
  valueLabels: readonly string[],
  yAxisWidth: number,
) {
  return barChartLayout(
    valueLabels,
    yAxisWidth,
    useMediaQuery("(max-width: 639px)"),
  );
}

/**
 * Truncate a categorical axis label from the RIGHT (keep the head, append "…")
 * so long names don't overflow the fixed YAxis width and get clipped on the
 * LEFT — which hides the start of the name (bitten by long location codes).
 * `max` is tuned per chart to its YAxis `width`.
 */
export function truncateLabel(value: string, max: number): string {
  return value.length > max ? `${value.slice(0, max - 1)}…` : value;
}
