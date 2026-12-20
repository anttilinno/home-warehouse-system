import { HATCH_GEOMETRY, seriesAt } from "./retroChartTheme";

// SVG <pattern>s for the hatched second lap of the series palette. Render inside
// the recharts chart; marks reference them via seriesFill(i, id).
export function SeriesHatchDefs({
  id,
  count,
}: Readonly<{ id: string; count: number }>) {
  const { size, stripe } = HATCH_GEOMETRY;
  return (
    <defs>
      {Array.from({ length: count }, (_, i) => ({
        pid: `${id}-${i}`,
        c: seriesAt(i),
      })).map(({ pid, c }) =>
        c.hatched ? (
          <pattern
            key={pid}
            id={pid}
            width={size}
            height={size}
            patternUnits="userSpaceOnUse"
            patternTransform="rotate(45)"
          >
            <rect width={size} height={size} fill={c.fill} />
            <rect width={stripe} height={size} fill={c.deep} />
          </pattern>
        ) : null,
      )}
    </defs>
  );
}

/** A url()-safe unique pattern id prefix (React's useId has colons/guillemets). */
export function hatchIdFrom(reactId: string): string {
  return `hatch${reactId.replace(/[^a-zA-Z0-9_-]/g, "")}`;
}
