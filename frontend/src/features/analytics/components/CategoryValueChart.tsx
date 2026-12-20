import {
  BarChart,
  Bar,
  Cell,
  XAxis,
  YAxis,
  CartesianGrid,
  LabelList,
} from "recharts";
import { useId } from "react";
import { Trans } from "@lingui/react/macro";
import { formatCents } from "@/lib/utils/money";
import { useChartColors } from "@/lib/useChartColors";
import type { CategoryStats } from "@/features/analytics/types";
import { RetroChartFrame } from "../charts/RetroChartFrame";
import { SeriesHatchDefs, hatchIdFrom } from "../charts/SeriesHatchDefs";
import {
  seriesFill,
  markProps,
  axisLineProps,
  axisTickStyle,
  categoryLabelStyle,
  valueLabelStyle,
  gridProps,
  truncateLabel,
  useBarChartLayout,
} from "../charts/retroChartTheme";

// ANL-01 — category inventory value as a horizontal bar, bars walking the
// ordered sketch-009 palette. Value axis is total_value (CENTS → formatCents).
export function CategoryValueChart({
  data,
}: Readonly<{ data: CategoryStats[] }>) {
  const { ink, grid, muted } = useChartColors();
  const hatchId = hatchIdFrom(useId());
  const isEmpty = data.length === 0;
  const layout = useBarChartLayout(
    data.map((c) => formatCents(c.total_value)),
    110,
  );
  return (
    <RetroChartFrame
      title={<Trans>Category breakdown</Trans>}
      accent="blue"
      isEmpty={isEmpty}
      height={layout.height}
      emptyLabel={<Trans>No category values for this range yet.</Trans>}
    >
      <BarChart layout="vertical" data={data} margin={layout.margin}>
        <SeriesHatchDefs id={hatchId} count={data.length} />
        <CartesianGrid {...gridProps(grid)} horizontal={false} />
        <XAxis
          type="number"
          tickFormatter={(v: number) => formatCents(v)}
          tick={axisTickStyle(muted)}
          axisLine={axisLineProps(ink)}
          tickLine={false}
        />
        <YAxis
          type="category"
          dataKey="name"
          width={layout.yWidth}
          interval={0}
          tickFormatter={(v: string) => truncateLabel(v, layout.maxChars)}
          tick={categoryLabelStyle(ink)}
          axisLine={axisLineProps(ink)}
          tickLine={false}
        />
        <Bar dataKey="total_value" isAnimationActive={false}>
          {data.map((c, i) => (
            <Cell
              key={c.id}
              fill={seriesFill(i, hatchId)}
              {...markProps(ink)}
            />
          ))}
          <LabelList
            dataKey="total_value"
            position="right"
            formatter={(v: unknown) => formatCents(Number(v))}
            style={valueLabelStyle(ink)}
          />
        </Bar>
      </BarChart>
    </RetroChartFrame>
  );
}
