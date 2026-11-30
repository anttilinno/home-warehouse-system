// Post-login destination (?next=), shared by password login and the OAuth/SSO
// callback. ?next= is set by RequireAuth and by the backend shortlink redirect.

// Open-redirect guard: resolve against our origin and keep it only if it stays
// same-origin — a prefix check alone lets "/\\evil.com" and "/\t/evil.com"
// through (browsers read both as "//evil.com"). /r/<code> is a backend route,
// not an SPA one, so it gets a real page load.
export function goNext(next: string | null, navigate: (to: string) => void) {
  const origin = globalThis.location.origin;
  const url = next?.startsWith("/") ? new URL(next, origin) : null;
  if (url?.origin !== origin) return navigate("/");
  const path = url.pathname + url.search + url.hash;
  if (path.startsWith("/r/")) globalThis.location.assign(path);
  else navigate(path);
}

// OAuth/SSO leaves the SPA for the provider and comes back on /auth/callback,
// so ?next= can't ride the URL. sessionStorage survives that round trip (same
// tab) without touching the backend's state handling. Validated on the way
// out by goNext, so a planted value can't redirect off-origin.
const KEY = "auth:next";

export function rememberNext(): void {
  const next = new URLSearchParams(globalThis.location.search).get("next");
  if (next) sessionStorage.setItem(KEY, next);
  else sessionStorage.removeItem(KEY);
}

export function takeNext(): string | null {
  const next = sessionStorage.getItem(KEY);
  sessionStorage.removeItem(KEY);
  return next;
}
