import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@lingui/react";
import { MemoryRouter } from "react-router";
import { encode } from "uqr";
import { i18n } from "@/lib/i18n";
import { server } from "@/test/msw/server";
import { normalizeScanCode } from "@/features/scan/normalizeScanCode";
import { LabelPrintPage, SHORTLINK_BASE, qrPath } from "./LabelPrintPage";
import { labelPrintPath } from "./labelPrintPath";

vi.mock("uqr", async (importOriginal) => {
  const mod = await importOriginal<typeof import("uqr")>();
  return { ...mod, encode: vi.fn(mod.encode) };
});

vi.mock("@/features/workspace/useWorkspace", () => ({
  useWorkspace: () => ({ currentWorkspaceId: "ws-1" }),
}));

function renderAt(path: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <I18nProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[path]}>
          <LabelPrintPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nProvider>,
  );
}

const loc = (id: string, name: string, short_code?: string) => ({
  id,
  workspace_id: "ws-1",
  name,
  short_code,
  is_archived: false,
  created_at: "2026-06-13T00:00:00Z",
  updated_at: "2026-06-13T00:00:00Z",
});

afterEach(() => {
  server.resetHandlers();
  vi.clearAllMocks();
});

beforeAll(() => {
  i18n.load("en", {});
  i18n.activate("en");
});

describe("LabelPrintPage", () => {
  it("renders one QR label per coded entity and counts the uncoded ones", async () => {
    server.use(
      http.get("/api/workspaces/:wsId/locations/:id", ({ params }) =>
        HttpResponse.json(
          params.id === "a"
            ? loc("a", "Garage", "GAR1")
            : loc("b", "Attic", undefined),
        ),
      ),
    );
    renderAt(labelPrintPath("location", ["a", "b"]));

    expect(
      await screen.findByText("Skipped (no short code): 1"),
    ).toBeInTheDocument();
    // On-screen preview (the print copy is portalled under <body>).
    const preview = screen.getAllByTestId("label")[0];
    expect(within(preview).getByText("GAR1")).toBeInTheDocument();
    expect(within(preview).getByText("Garage")).toBeInTheDocument();
    expect(screen.getAllByTestId("label")).toHaveLength(2); // preview + print
    expect(encode).toHaveBeenCalledWith(
      `${SHORTLINK_BASE}GAR1`,
      expect.anything(),
    );
  });

  it("the QR payload is what the in-app scanner reads back as the code", () => {
    expect(normalizeScanCode(`${SHORTLINK_BASE}GAR1`)).toBe("GAR1");
    const { size, d } = qrPath(`${SHORTLINK_BASE}GAR1`);
    expect(size).toBeGreaterThanOrEqual(21);
    expect(d).toMatch(/^M\d+ \d+h1v1h-1z/);
  });

  it("an unknown type or empty ids shows the empty state", () => {
    renderAt("/labels/print?type=nope&ids=a");
    expect(screen.getByText("NOTHING TO PRINT")).toBeInTheDocument();
  });
});
