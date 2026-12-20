import { get, post } from "@/lib/api";

// GET/POST /workspaces/{ws}/favorites — the caller's own pins (per user, per
// workspace). Only ITEM favorites have a UI; LOCATION/CONTAINER stay unused.
export interface Favorite {
  id: string;
  favorite_type: "ITEM" | "LOCATION" | "CONTAINER";
  item_id?: string;
  location_id?: string;
  container_id?: string;
  created_at: string;
}

export const favoritesApi = {
  list(wsId: string): Promise<{ items: Favorite[] }> {
    return get<{ items: Favorite[] }>(`/workspaces/${wsId}/favorites`);
  },

  // Toggle: adds the pin if absent, removes it if present.
  toggleItem(wsId: string, itemId: string): Promise<{ added: boolean }> {
    return post<{ added: boolean }>(`/workspaces/${wsId}/favorites`, {
      favorite_type: "ITEM",
      target_id: itemId,
    });
  },
};
