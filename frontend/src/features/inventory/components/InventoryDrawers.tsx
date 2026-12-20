import { MovementsDrawer } from "./MovementsDrawer";
import { RepairsDrawer } from "@/features/repairs/components/RepairsDrawer";
import { MaintenanceDrawer } from "@/features/maintenance/components/MaintenanceDrawer";
import type { Inventory } from "@/lib/types";

// Phase 10b refactor — the three right-hand drawers (movements / repairs /
// maintenance) the inventory list mounts, each resolving its item name from the
// loaded entries (server-joined item_name) by the open id. Each drawer no-ops
// when its id is null.
export function InventoryDrawers({
  entries,
  movementsId,
  repairsId,
  maintenanceId,
  onCloseMovements,
  onCloseRepairs,
  onCloseMaintenance,
}: Readonly<{
  entries: Inventory[];
  movementsId: string | null;
  repairsId: string | null;
  maintenanceId: string | null;
  onCloseMovements: () => void;
  onCloseRepairs: () => void;
  onCloseMaintenance: () => void;
}>) {
  const nameFor = (id: string | null) =>
    id ? entries.find((e) => e.id === id)?.item_name : undefined;

  return (
    <>
      <MovementsDrawer
        invId={movementsId}
        itemName={nameFor(movementsId)}
        onClose={onCloseMovements}
      />
      <RepairsDrawer
        invId={repairsId}
        itemName={nameFor(repairsId)}
        onClose={onCloseRepairs}
      />
      <MaintenanceDrawer
        invId={maintenanceId}
        itemName={nameFor(maintenanceId)}
        onClose={onCloseMaintenance}
      />
    </>
  );
}
