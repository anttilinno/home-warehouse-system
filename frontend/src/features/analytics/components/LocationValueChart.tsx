import {
  BarChart,
  Bar,
  Cell,
  XAxis,
  YAxis,
  CartesianGrid,
  LabelList,
} from "recharts";
import { Trans } from "@lingui/react/macro";
import { formatCents } from "@/lib/utils/money";
import { useChartColors } from "@/lib/useChartColors";
import type { LocationInventoryValue } from "@/features/analytics/types";
import { RetroChartFrame } from "../charts/RetroChartFrame";
import {
  SERIES_MINT,
  markProps,
  axisLineProps,
  axisTickStyle,
  categoryLabelStyle,
  valueLabelStyle,
  gridProps,
  truncateLabel,
  useBarChartLayout,
} from "../charts/retroChartTheme";

// ANL-01 — location inventory value as a single-series horizontal bar. Per the
// sketch-009 single-series rule, the whole series takes the title-bar's mint
// accent. Value = total_value (CENTS → formatCents).
export function LocationValueChart({
  data,
}: Readonly<{
  data: LocationInventoryValue[];
}>) {
  const { ink, grid, muted } = useChartColors();
  const isEmpty = data.length === 0;
  const layout = useBarChartLayout(
    data.map((l) => formatCents(l.total_value)),
    110,
  );
  return (
    <RetroChartFrame
      title={<Trans>Location value</Trans>}
      accent="mint"
      isEmpty={isEmpty}
      height={layout.height}
      emptyLabel={<Trans>No location values for this range yet.</Trans>}
    >
      <BarChart layout="vertical" data={data} margin={layout.margin}>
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
          {data.map((l) => (
            <Cell key={l.id} fill={SERIES_MINT.fill} {...markProps(ink)} />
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
