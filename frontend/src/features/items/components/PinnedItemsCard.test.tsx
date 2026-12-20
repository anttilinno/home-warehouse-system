import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@lingui/react";
import { MemoryRouter } from "react-router";
import { i18n } from "@/lib/i18n";
import { server } from "@/test/msw/server";
import { PinnedItemsCard } from "./PinnedItemsCard";

vi.mock("@/features/workspace/useWorkspace", () => ({
  useWorkspace: () => ({ currentWorkspaceId: "ws-A" }),
}));

beforeAll(() => {
  i18n.load("en", {});
  i18n.activate("en");
});
afterEach(() => server.resetHandlers());

function renderCard() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <I18nProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PinnedItemsCard />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nProvider>,
  );
}

it("links each pinned item by name", async () => {
  server.use(
    http.get("/api/workspaces/:wsId/favorites", () =>
      HttpResponse.json({
        items: [
          { id: "f-1", favorite_type: "ITEM", item_id: "it-9", created_at: "" },
          {
            id: "f-2",
            favorite_type: "LOCATION",
            location_id: "l-1",
            created_at: "",
          },
        ],
      }),
    ),
    http.get("/api/workspaces/:wsId/items/:id", ({ params }) =>
      HttpResponse.json({ id: params.id, name: "Drill", workspace_id: "ws-A" }),
    ),
  );
  renderCard();
  const link = await screen.findByRole("link", { name: /drill/i });
  expect(link).toHaveAttribute("href", "/items/it-9");
  expect(screen.getAllByRole("link")).toHaveLength(1);
});

it("renders nothing when nothing is pinned", async () => {
  const { container } = renderCard();
  await new Promise((r) => setTimeout(r, 50));
  expect(container).toBeEmptyDOMElement();
});
