import { useMemo } from "react";
import { createPortal } from "react-dom";
import { useNavigate, useSearchParams } from "react-router";
import { Trans, useLingui } from "@lingui/react/macro";
import { useQueries } from "@tanstack/react-query";
import { encode } from "uqr";
import { BevelButton, RetroEmptyState, Window } from "@/components/retro";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { containerApi } from "@/lib/api/container";
import { itemsApi } from "@/lib/api/items";
import { locationApi } from "@/lib/api/location";
import type { LabelEntityType } from "./labelPrintPath";

// /labels/print?type=location|container|item&ids=a,b — a printable sheet of
// 40×14 mm QR labels (docs/LABEL-PRINT.md: QR left, short code + name right).
// The QR encodes the s.go shortlink printed labels have always carried; Angie
// rewrites s.go/{code} → the backend /r/{code} resolver, and the in-app scanner
// strips it back to the bare code (normalizeScanCode).
//
// Printing: the sheet is rendered twice — inline as an on-screen preview, and
// portalled straight under <body> for print, where globals.css hides every
// other body child. That keeps the app chrome (and its scroll container) out of
// the printout without the print route leaving the AppShell.

export const SHORTLINK_BASE = "https://s.go/";

const FETCHERS: Record<
  LabelEntityType,
  (wsId: string, id: string) => Promise<{ name: string; short_code?: string }>
> = {
  location: locationApi.get,
  container: containerApi.get,
  item: itemsApi.get,
};

function isLabelType(v: string | null): v is LabelEntityType {
  return v === "location" || v === "container" || v === "item";
}

export interface Label {
  id: string;
  name: string;
  code: string;
}

// Modules → one SVG path of 1×1 squares. ECC "M" per LABEL-PRINT.md: a short
// URL stays low-density, so the dots print large on a 14 mm square.
export function qrPath(value: string): { size: number; d: string } {
  const { size, data } = encode(value, { ecc: "M", border: 1 });
  let d = "";
  data.forEach((row, y) => {
    row.forEach((dark, x) => {
      if (dark) d += `M${x} ${y}h1v1h-1z`;
    });
  });
  return { size, d };
}

function QrCode({ value }: Readonly<{ value: string }>) {
  const { size, d } = useMemo(() => qrPath(value), [value]);
  return (
    <svg
      viewBox={`0 0 ${size} ${size}`}
      shapeRendering="crispEdges"
      aria-hidden="true"
      className="h-[14mm] w-[14mm] shrink-0"
    >
      <rect width={size} height={size} fill="#fff" />
      <path d={d} fill="#000" />
    </svg>
  );
}

function LabelSheet({
  labels,
  className = "",
}: Readonly<{ labels: Label[]; className?: string }>) {
  return (
    <div
      className={`label-sheet flex flex-wrap content-start gap-[2mm] bg-white p-[4mm] text-black ${className}`}
    >
      {labels.map((l) => (
        <div
          key={l.id}
          data-testid="label"
          className="flex h-[14mm] w-[40mm] break-inside-avoid items-center gap-[1.5mm] overflow-hidden border border-dashed border-black/40 pr-[1.5mm]"
        >
          <QrCode value={`${SHORTLINK_BASE}${l.code}`} />
          <div className="flex min-w-0 flex-col leading-tight">
            <span className="truncate font-mono text-[9pt] font-bold">
              {l.code}
            </span>
            <span className="line-clamp-2 text-[6.5pt]">{l.name}</span>
          </div>
        </div>
      ))}
    </div>
  );
}

export function LabelPrintPage() {
  const { t } = useLingui();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const { currentWorkspaceId } = useWorkspace();
  const wsId = currentWorkspaceId ?? "";
  const type = params.get("type");
  const ids = [
    ...new Set((params.get("ids") ?? "").split(",").filter(Boolean)),
  ];
  const fetcher = isLabelType(type) ? FETCHERS[type] : null;

  const results = useQueries({
    queries: ids.map((id) => ({
      queryKey: ["labels", wsId, type, id],
      queryFn: () => (fetcher as NonNullable<typeof fetcher>)(wsId, id),
      enabled: Boolean(wsId && fetcher),
      retry: false,
    })),
  });

  if (!fetcher || ids.length === 0) {
    return (
      <div className="mx-auto max-w-[1280px]">
        <Window title={<Trans>PRINT LABELS</Trans>} titlebarVariant="blue">
          <RetroEmptyState
            eyebrow={<Trans>Labels</Trans>}
            heading={<Trans>NOTHING TO PRINT</Trans>}
            body={
              <Trans>
                Open a location, container, or item and choose Print label.
              </Trans>
            }
          />
        </Window>
      </div>
    );
  }

  const loading = results.some((r) => r.isPending);
  const failed = results.filter((r) => r.isError).length;
  const labels: Label[] = [];
  let noCode = 0;
  results.forEach((r, i) => {
    if (!r.data) return;
    if (r.data.short_code) {
      labels.push({ id: ids[i], name: r.data.name, code: r.data.short_code });
    } else noCode++;
  });

  return (
    <div className="mx-auto max-w-[1280px]">
      <Window
        title={<Trans>PRINT LABELS</Trans>}
        titlebarVariant="blue"
        actions={
          <span className="flex items-center gap-sp-1">
            <BevelButton
              className="!px-[8px] !py-[2px] !text-11"
              onClick={() => navigate(-1)}
            >
              <Trans>← BACK</Trans>
            </BevelButton>
            <BevelButton
              variant="mint"
              className="!px-[8px] !py-[2px] !text-11"
              disabled={loading || labels.length === 0}
              onClick={() => globalThis.print()}
            >
              <Trans>PRINT</Trans>
            </BevelButton>
          </span>
        }
      >
        <div className="flex flex-col gap-sp-3">
          <p className="text-13 text-fg-muted">
            {loading
              ? t`Loading…`
              : t`Labels: ${labels.length} · 40 × 14 mm · print at 100% scale`}
          </p>
          {noCode > 0 && (
            <p className="text-13 text-fg-muted">
              {t`Skipped (no short code): ${noCode}`}
            </p>
          )}
          {failed > 0 && (
            <p className="text-13 text-danger">{t`Couldn't load: ${failed}`}</p>
          )}
          <LabelSheet labels={labels} className="border-2 border-border-ink" />
        </div>
      </Window>
      {createPortal(
        <LabelSheet labels={labels} className="hidden print:flex" />,
        document.body,
      )}
    </div>
  );
}
