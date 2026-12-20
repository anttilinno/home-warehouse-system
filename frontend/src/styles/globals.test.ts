import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Text-level guards for globals.css rules jsdom can't render. Resolve from the
// package root (vitest cwd) — import.meta.url is http-scheme under jsdom.
const css = readFileSync(join(process.cwd(), "src/styles/globals.css"), "utf8");

describe("dark selected table row", () => {
  it("remaps --fg-muted so muted cells keep on-accent contrast", () => {
    expect(css).toMatch(
      /\[data-theme="dark"\] \.rtable tbody tr\[aria-selected="true"\] \{\s*--fg-muted: var\(--fg-on-accent\)/,
    );
  });
});

describe("Russian display face", () => {
  it("swaps Silkscreen (latin-only) for IBM Plex Mono under :lang(ru) only", () => {
    expect(css).toMatch(
      /:lang\(ru\) \.font-display \{\s*font-family: var\(--font-mono\)/,
    );
    expect(css).not.toMatch(/:lang\(et\)/);
  });
});

describe("RetroTable card rows below md", () => {
  const mobile = css.slice(css.indexOf("@media (max-width: 767px)"));

  it("paints stripe / hover / selection on the row, not per cell", () => {
    expect(mobile).toMatch(
      /\.rtable tbody tr:nth-child\(even\) \{\s*background/,
    );
    expect(mobile).toMatch(
      /\.rtable tbody tr\[aria-selected="true"\] \{\s*background/,
    );
    expect(mobile).toMatch(
      /\.rtable tbody tr td,[^{]*\{\s*background: transparent/,
    );
  });
});
