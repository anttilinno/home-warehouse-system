import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { I18nProvider } from "@lingui/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { i18n } from "@/lib/i18n";
import { server } from "@/test/msw/server";

const successToast = vi.fn();
vi.mock("@/components/retro", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/components/retro")>();
  return {
    ...actual,
    retroToast: Object.assign(() => undefined, actual.retroToast, {
      success: (...a: unknown[]) => successToast(...a),
    }),
  };
});

import { ForgotPasswordPage, ResetPasswordPage } from "./PasswordResetPages";

const FORGOT = "/api/auth/forgot-password";
const RESET = "/api/auth/reset-password";

function renderAt(entry: string) {
  return render(
    <I18nProvider i18n={i18n}>
      <MemoryRouter initialEntries={[entry]}>
        <Routes>
          <Route path="/forgot-password" element={<ForgotPasswordPage />} />
          <Route path="/reset-password" element={<ResetPasswordPage />} />
          <Route path="/login" element={<div>login sentinel</div>} />
        </Routes>
      </MemoryRouter>
    </I18nProvider>,
  );
}

afterEach(() => {
  server.resetHandlers();
  successToast.mockClear();
});

describe("ForgotPasswordPage", () => {
  it("posts the email and shows the same confirmation for any account", async () => {
    let body: unknown;
    server.use(
      http.post(FORGOT, async ({ request }) => {
        body = await request.json();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderAt("/forgot-password");
    await user.type(screen.getByLabelText(/email/i), "ada@example.com");
    await user.click(screen.getByRole("button", { name: /send reset link/i }));

    expect(await screen.findByRole("status")).toHaveTextContent(
      /if an account exists/i,
    );
    expect(body).toEqual({ email: "ada@example.com" });
  });

  it("shows a retry band when the request fails (e.g. rate limited)", async () => {
    server.use(
      http.post(FORGOT, () =>
        HttpResponse.json({ detail: "slow down" }, { status: 429 }),
      ),
    );
    const user = userEvent.setup();
    renderAt("/forgot-password");
    await user.type(screen.getByLabelText(/email/i), "ada@example.com");
    await user.click(screen.getByRole("button", { name: /send reset link/i }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/try again/i);
  });
});

describe("ResetPasswordPage", () => {
  async function fill(
    user: ReturnType<typeof userEvent.setup>,
    pw: string,
    confirm = pw,
  ) {
    await user.type(screen.getByLabelText(/new password/i), pw);
    await user.type(screen.getByLabelText(/confirm password/i), confirm);
    await user.click(screen.getByRole("button", { name: /set new password/i }));
  }

  it("sends token + password, toasts and goes to /login", async () => {
    let body: unknown;
    server.use(
      http.post(RESET, async ({ request }) => {
        body = await request.json();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderAt("/reset-password?token=abc123");
    await fill(user, "brandnewpass");

    expect(await screen.findByText("login sentinel")).toBeInTheDocument();
    expect(body).toEqual({ token: "abc123", password: "brandnewpass" });
    expect(successToast).toHaveBeenCalledTimes(1);
  });

  it("blocks short or mismatched passwords without calling the API", async () => {
    let calls = 0;
    server.use(
      http.post(RESET, () => {
        calls += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderAt("/reset-password?token=abc123");
    await fill(user, "short");
    expect(
      await screen.findByText(/at least 8 characters/i),
    ).toBeInTheDocument();
    await user.clear(screen.getByLabelText(/new password/i));
    await user.clear(screen.getByLabelText(/confirm password/i));
    await fill(user, "brandnewpass", "different1");
    expect(await screen.findByText(/don't match/i)).toBeInTheDocument();
    expect(calls).toBe(0);
  });

  it("a rejected (400) token switches to the invalid-link state", async () => {
    server.use(
      http.post(RESET, () =>
        HttpResponse.json({ detail: "expired" }, { status: 400 }),
      ),
    );
    const user = userEvent.setup();
    renderAt("/reset-password?token=stale");
    await fill(user, "brandnewpass");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /invalid, used or expired/i,
    );
    expect(
      screen.getByRole("link", { name: /request a new link/i }),
    ).toHaveAttribute("href", "/forgot-password");
  });

  it("no token in the URL shows the invalid-link state straight away", () => {
    renderAt("/reset-password");
    expect(screen.getByRole("alert")).toHaveTextContent(
      /invalid, used or expired/i,
    );
    expect(
      screen.queryByRole("button", { name: /set new password/i }),
    ).toBeNull();
  });
});
