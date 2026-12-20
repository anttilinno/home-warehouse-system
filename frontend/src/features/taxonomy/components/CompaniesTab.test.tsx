import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@lingui/react";
import { i18n } from "@/lib/i18n";
import { server } from "@/test/msw/server";
import { ModalStackProvider } from "@/components/modal";
import { RetroToaster } from "@/components/retro";
import type { Company } from "@/lib/api/companies";
import { CompaniesTab } from "./CompaniesTab";

vi.mock("@/features/workspace/useWorkspace", () => ({
  useWorkspace: () => ({
    currentWorkspaceId: "ws-1",
    setWorkspace: vi.fn(),
    workspaces: [],
    isLoading: false,
  }),
}));

const ACME: Company = {
  id: "c-1",
  workspace_id: "ws-1",
  name: "Acme",
  website: "https://acme.example",
  is_archived: false,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

function mockList(items: Company[]) {
  server.use(
    http.get("/api/workspaces/:wsId/companies", () =>
      HttpResponse.json({
        items,
        total: items.length,
        page: 1,
        total_pages: 1,
      }),
    ),
  );
}

function renderTab() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <I18nProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <ModalStackProvider>
          <RetroToaster />
          <CompaniesTab />
        </ModalStackProvider>
      </QueryClientProvider>
    </I18nProvider>,
  );
}

afterEach(() => server.resetHandlers());

describe("CompaniesTab", () => {
  beforeAll(() => {
    i18n.load("en", {});
    i18n.activate("en");
  });

  it("renders rows from the paginated { items } envelope, website as a link", async () => {
    mockList([ACME]);
    renderTab();
    expect(await screen.findByText("Acme")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "https://acme.example" }),
    ).toHaveAttribute("href", "https://acme.example");
  });

  it("shows the empty state when there are no companies", async () => {
    mockList([]);
    renderTab();
    expect(await screen.findByText(/no companies yet/i)).toBeInTheDocument();
  });

  it("creates a company, omitting blank optional fields", async () => {
    mockList([]);
    let body: unknown;
    server.use(
      http.post("/api/workspaces/:wsId/companies", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({
          ...ACME,
          name: "Bosch",
          website: undefined,
        });
      }),
    );
    const user = userEvent.setup();
    renderTab();
    await screen.findByText(/no companies yet/i);
    await user.click(
      screen.getAllByRole("button", { name: /add company/i })[0],
    );
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText(/name/i), "Bosch");
    await user.click(
      within(dialog).getByRole("button", { name: /save company/i }),
    );
    await waitFor(() => expect(body).toEqual({ name: "Bosch" }));
  });

  it("editing sends cleared fields so a website can be removed", async () => {
    mockList([ACME]);
    let body: unknown;
    server.use(
      http.patch("/api/workspaces/:wsId/companies/:id", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json(ACME);
      }),
    );
    const user = userEvent.setup();
    renderTab();
    await user.click(await screen.findByRole("button", { name: "Edit Acme" }));
    const dialog = await screen.findByRole("dialog");
    await user.clear(within(dialog).getByLabelText(/website/i));
    await user.click(
      within(dialog).getByRole("button", { name: /save changes/i }),
    );
    await waitFor(() =>
      expect(body).toEqual({ name: "Acme", website: "", notes: "" }),
    );
  });

  it("does not render a javascript: website as a link", async () => {
    mockList([{ ...ACME, website: "javascript:alert(1)" }]);
    renderTab();
    expect(await screen.findByText("javascript:alert(1)")).toBeInTheDocument();
    expect(screen.queryByRole("link")).toBeNull();
  });
});
