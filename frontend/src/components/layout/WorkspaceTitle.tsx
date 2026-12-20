import type { ReactNode } from "react";
import { useWorkspace } from "@/features/workspace/useWorkspace";

// List-page Window titles: "ITEMS — <workspace>". The workspace suffix shows
// from md up only — below that it truncated the title ("ITEMS — SEED T…") and
// the TopBar workspace pill is hidden below sm anyway, so phones get the bare
// page name (UX-FOLLOWUPS-PLAN #2).
export function WorkspaceTitle({
  children,
}: Readonly<{ children: ReactNode }>) {
  const { currentWorkspaceId, workspaces } = useWorkspace();
  const name = workspaces?.find((w) => w.id === currentWorkspaceId)?.name;
  return (
    <>
      {children}
      {name && <span className="max-md:hidden"> — {name}</span>}
    </>
  );
}
