import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@lingui/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { i18n } from "@/lib/i18n";
import { server } from "@/test/msw/server";
import { ModalStackProvider } from "@/components/modal";
import { LocationDetailPage } from "./LocationDetailPage";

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
        <ModalStackProvider>
          <MemoryRouter initialEntries={[path]}>
            <Routes>
              <Route path="/locations/:id" element={<LocationDetailPage />} />
            </Routes>
          </MemoryRouter>
        </ModalStackProvider>
      </QueryClientProvider>
    </I18nProvider>,
  );
}

afterEach(() => server.resetHandlers());

beforeAll(() => {
  i18n.load("en", {});
  i18n.activate("en");
});

describe("LocationDetailPage", () => {
  it("shows the ancestor trail, sub-locations, containers and stock here", async () => {
    server.use(
      http.get("/api/workspaces/:wsId/locations/:id/breadcrumb", () =>
        HttpResponse.json({
          breadcrumb: [
            { id: "loc-0", name: "House", short_code: "HOUS" },
            { id: "loc-1", name: "Garage", short_code: "GAR1" },
          ],
        }),
      ),
      http.get("/api/workspaces/:wsId/locations/:id/photos", () =>
        HttpResponse.json({ items: [] }),
      ),
      http.get("/api/workspaces/:wsId/inventory/by-location/:locationId", () =>
        HttpResponse.json({
          items: [
            {
              id: "inv-9",
              workspace_id: "ws-1",
              item_id: "it-1",
              location_id: "loc-1",
              container_id: "cont-1",
              // Server-joined names (no items-page lookup: item #101+ works).
              item_name: "Item Beyond Page One",
              container_name: "Toolbox A",
              quantity: 3,
              condition: "GOOD",
              status: "AVAILABLE",
              is_archived: false,
              created_at: "2026-06-13T00:00:00Z",
              updated_at: "2026-06-13T00:00:00Z",
            },
          ],
        }),
      ),
    );
    renderAt("/locations/loc-1");

    // Title (fixture loc-1 = Garage) + the ancestor link (self is not repeated).
    expect(await screen.findByRole("link", { name: "House" })).toHaveAttribute(
      "href",
      "/locations/loc-0",
    );
    // Sub-location from the cached list (Shelf A nests under loc-1).
    expect(
      await screen.findByRole("link", { name: "Shelf A" }),
    ).toHaveAttribute("href", "/locations/loc-2");
    // Container at this location (fixture cont-1 = Toolbox A).
    expect(
      await screen.findByRole("link", { name: "Toolbox A" }),
    ).toBeVisible();
    // Stock row: qty + server-joined item/container names from by-location.
    expect(await screen.findByText("3")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Item Beyond Page One" }),
    ).toHaveAttribute("href", "/items/it-1");
    expect(screen.getAllByText("Toolbox A")).toHaveLength(2);
    expect(
      screen.getByRole("button", { name: "PRINT LABEL" }),
    ).toBeInTheDocument();
  });

  it("a 404 renders the not-found state", async () => {
    server.use(
      http.get("/api/workspaces/:wsId/locations/:id", () =>
        HttpResponse.json({ detail: "not found" }, { status: 404 }),
      ),
    );
    renderAt("/locations/missing");
    expect(await screen.findByText("LOCATION NOT FOUND")).toBeInTheDocument();
  });
});
