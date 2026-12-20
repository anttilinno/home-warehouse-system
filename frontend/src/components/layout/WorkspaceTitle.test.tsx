import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { WorkspaceTitle } from "./WorkspaceTitle";

vi.mock("@/features/workspace/useWorkspace", () => ({
  useWorkspace: () => ({
    currentWorkspaceId: "ws-1",
    workspaces: [{ id: "ws-1", name: "Seed Test Workspace" }],
  }),
}));

describe("WorkspaceTitle", () => {
  it("keeps the page name and hides the workspace suffix below md", () => {
    render(<WorkspaceTitle>ITEMS</WorkspaceTitle>);
    expect(screen.getByText("ITEMS", { exact: false })).toBeTruthy();
    const suffix = screen.getByText(/Seed Test Workspace/);
    expect(suffix.className).toContain("max-md:hidden");
  });
});
