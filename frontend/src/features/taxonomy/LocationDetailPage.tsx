import { useMemo, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { Trans, useLingui } from "@lingui/react/macro";
import { useQuery } from "@tanstack/react-query";
import {
  BevelButton,
  RetroEmptyState,
  RetroTable,
  Window,
} from "@/components/retro";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { labelPrintPath } from "@/features/labels/labelPrintPath";
import { HttpError } from "@/lib/api";
import { inventoryApi } from "@/lib/api/inventory";
import { itemsApi } from "@/lib/api/items";
import { locationApi, type LocationCrumb } from "@/lib/api/location";
import { useContainersQuery } from "./hooks/useContainersQuery";
import { useLocationsQuery } from "./hooks/useLocationsQuery";
import { LocationFormDialog } from "./components/LocationFormDialog";
import { LocationPhotoStrip } from "./components/LocationPhotoStrip";

// /locations/:id — what is physically here: the ancestor trail, the photos the
// phone captured, sub-locations, containers, and the inventory stored directly
// at this location. Children + containers come from the cached taxonomy lists
// (same 100-row ceiling as the Locations/Containers tabs); inventory is the
// scoped by-location read, with item names joined from the shared items page.

const LINK = "text-fg-ink underline-offset-2 hover:underline";

function Section({
  title,
  action,
  children,
}: Readonly<{ title: ReactNode; action?: ReactNode; children: ReactNode }>) {
  return (
    <section className="flex flex-col gap-sp-2">
      <div className="flex items-center gap-sp-2">
        <h2 className="text-11 font-bold uppercase tracking-8 text-fg-muted">
          {title}
        </h2>
        {action}
      </div>
      {children}
    </section>
  );
}

function Trail({ crumbs }: Readonly<{ crumbs: LocationCrumb[] }>) {
  const { t } = useLingui();
  // The backend trail ends with the location itself — show only ancestors.
  const ancestors = crumbs.slice(0, -1);
  if (ancestors.length === 0) return null;
  return (
    <nav
      aria-label={t`Location path`}
      className="flex flex-wrap items-center gap-sp-1 text-13 text-fg-muted"
    >
      {ancestors.map((c) => (
        <span key={c.id} className="inline-flex items-center gap-sp-1">
          <Link to={`/locations/${c.id}`} className={LINK}>
            {c.name}
          </Link>
          <span aria-hidden="true">›</span>
        </span>
      ))}
    </nav>
  );
}

function LocationInventory({
  wsId,
  locationId,
  containerName,
}: Readonly<{
  wsId: string;
  locationId: string;
  containerName: (id: string) => string | undefined;
}>) {
  const entriesQuery = useQuery({
    queryKey: ["inventory", wsId, "by-location", locationId],
    queryFn: () => inventoryApi.byLocation(wsId, locationId),
    enabled: Boolean(wsId),
  });
  // Same key as InventoryListPage's join → shared cache (100-item ceiling).
  const itemsQuery = useQuery({
    queryKey: ["items", wsId, { limit: 100, page: 1 }],
    queryFn: () => itemsApi.list(wsId, { limit: 100, page: 1 }),
    enabled: Boolean(wsId),
    retry: false,
  });
  const itemName = (id: string) =>
    itemsQuery.data?.items.find((i) => i.id === id)?.name;

  const entries = (entriesQuery.data ?? []).filter((e) => !e.is_archived);
  if (entriesQuery.isLoading) {
    return (
      <p className="font-mono text-13 text-fg-muted">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (entries.length === 0) {
    return (
      <p className="text-13 text-fg-muted">
        <Trans>No inventory stored directly here.</Trans>
      </p>
    );
  }
  return (
    <RetroTable>
      <thead>
        <tr>
          <th>
            <Trans>Item</Trans>
          </th>
          <th>
            <Trans>Container</Trans>
          </th>
          <th className="text-right">
            <Trans>Qty</Trans>
          </th>
        </tr>
      </thead>
      <tbody>
        {entries.map((e) => (
          <tr key={e.id}>
            <td>
              <Link to={`/items/${e.item_id}`} className={LINK}>
                {itemName(e.item_id) ?? "—"}
              </Link>
            </td>
            <td className="text-fg-muted">
              {(e.container_id && containerName(e.container_id)) || "—"}
            </td>
            <td className="mono text-right">{e.quantity}</td>
          </tr>
        ))}
      </tbody>
    </RetroTable>
  );
}

function Shell({ children }: Readonly<{ children: ReactNode }>) {
  return (
    <div className="mx-auto max-w-[1280px]">
      <Window title={<Trans>LOCATION</Trans>} titlebarVariant="mint">
        {children}
      </Window>
    </div>
  );
}

export function LocationDetailPage() {
  const navigate = useNavigate();
  const { currentWorkspaceId } = useWorkspace();
  const wsId = currentWorkspaceId ?? "";
  const { id = "" } = useParams();
  const [editOpen, setEditOpen] = useState(false);

  const locationQuery = useQuery({
    queryKey: ["locations", wsId, "detail", id],
    queryFn: () => locationApi.get(wsId, id),
    enabled: Boolean(wsId && id),
    retry: false,
  });
  const trailQuery = useQuery({
    queryKey: ["locations", wsId, "breadcrumb", id],
    queryFn: () => locationApi.breadcrumb(wsId, id),
    enabled: Boolean(wsId && id),
  });
  const { rows: locations } = useLocationsQuery();
  const { rows: containers } = useContainersQuery();

  const children = useMemo(
    () => locations.filter((l) => l.parent_location === id && !l.is_archived),
    [locations, id],
  );
  const here = useMemo(
    () => containers.filter((c) => c.location_id === id && !c.is_archived),
    [containers, id],
  );
  const containerName = (cid: string) =>
    containers.find((c) => c.id === cid)?.name;

  const location = locationQuery.data;
  const notFound =
    locationQuery.error instanceof HttpError &&
    locationQuery.error.status === 404;

  if (notFound) {
    return (
      <Shell>
        <RetroEmptyState
          eyebrow={<Trans>Locations</Trans>}
          heading={<Trans>LOCATION NOT FOUND</Trans>}
          body={<Trans>This location may have been deleted.</Trans>}
          action={{
            label: <Trans>← BACK TO LOCATIONS</Trans>,
            onClick: () => navigate("/taxonomy?tab=locations"),
          }}
        />
      </Shell>
    );
  }
  if (locationQuery.isError) {
    return (
      <Shell>
        <RetroEmptyState
          eyebrow={<Trans>Locations</Trans>}
          heading={<Trans>COULDN'T LOAD LOCATION</Trans>}
          body={<Trans>Something went wrong. Try again.</Trans>}
          action={{
            label: <Trans>RETRY</Trans>,
            onClick: () => locationQuery.refetch(),
          }}
        />
      </Shell>
    );
  }
  if (!location) {
    return (
      <Shell>
        <p className="font-mono text-13 text-fg-muted">
          <Trans>Loading…</Trans>
        </p>
      </Shell>
    );
  }

  const small = "!px-[8px] !py-[2px] !text-11";

  return (
    <div className="mx-auto max-w-[1280px]">
      <Window
        title={location.name}
        titlebarVariant="mint"
        actions={
          <span className="flex items-center gap-sp-1">
            <BevelButton className={small} onClick={() => setEditOpen(true)}>
              <Trans>EDIT</Trans>
            </BevelButton>
            {location.short_code && (
              <BevelButton
                className={small}
                onClick={() =>
                  navigate(labelPrintPath("location", [location.id]))
                }
              >
                <Trans>PRINT LABEL</Trans>
              </BevelButton>
            )}
          </span>
        }
      >
        <div className="flex flex-col gap-sp-4">
          <div className="flex flex-col gap-sp-1">
            <Trail crumbs={trailQuery.data ?? []} />
            {location.short_code && (
              <span className="font-mono text-13 text-fg-muted">
                {location.short_code}
              </span>
            )}
            {location.description && (
              <p className="text-14 text-fg-ink">{location.description}</p>
            )}
          </div>

          <LocationPhotoStrip locationId={location.id} />

          {children.length > 0 && (
            <Section title={<Trans>Sub-locations</Trans>}>
              <ul className="flex flex-col gap-sp-1">
                {children.map((c) => (
                  <li key={c.id}>
                    <Link to={`/locations/${c.id}`} className={LINK}>
                      {c.name}
                    </Link>
                  </li>
                ))}
              </ul>
            </Section>
          )}

          {here.length > 0 && (
            <Section
              title={<Trans>Containers</Trans>}
              action={
                <BevelButton
                  className={small}
                  onClick={() =>
                    navigate(
                      labelPrintPath(
                        "container",
                        here.map((c) => c.id),
                      ),
                    )
                  }
                >
                  <Trans>PRINT LABELS</Trans>
                </BevelButton>
              }
            >
              <ul className="flex flex-col gap-sp-1">
                {here.map((c) => (
                  <li key={c.id} className="flex items-baseline gap-sp-2">
                    <Link
                      to={`/taxonomy?tab=containers&focus=${c.id}`}
                      className={LINK}
                    >
                      {c.name}
                    </Link>
                    {c.short_code && (
                      <span className="font-mono text-11 text-fg-muted">
                        {c.short_code}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
            </Section>
          )}

          <Section title={<Trans>Inventory</Trans>}>
            <LocationInventory
              wsId={wsId}
              locationId={location.id}
              containerName={containerName}
            />
          </Section>
        </div>
      </Window>

      <LocationFormDialog
        open={editOpen}
        location={location}
        onClose={() => setEditOpen(false)}
      />
    </div>
  );
}
