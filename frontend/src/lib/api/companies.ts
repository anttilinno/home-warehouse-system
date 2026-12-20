import { del, get, patch, post } from "@/lib/api";

// F4 — companies/brands CRUD (company/handler.go). The list is a PAGINATED
// envelope { items, total, page, total_pages }; limit max is 100.

export interface Company {
  id: string;
  workspace_id: string;
  name: string;
  website?: string;
  notes?: string;
  is_archived: boolean;
  created_at: string;
  updated_at: string;
}

export interface CreateCompanyBody {
  name: string; // required 1..255
  website?: string;
  notes?: string;
}

export type UpdateCompanyBody = Partial<CreateCompanyBody>;

export const companiesApi = {
  // ponytail: first page of 100 only; paginate if a workspace ever has more.
  list(wsId: string): Promise<Company[]> {
    return get<{ items: Company[] }>(
      `/workspaces/${wsId}/companies?limit=100`,
    ).then((res) => res.items);
  },
  create(wsId: string, body: CreateCompanyBody): Promise<Company> {
    return post<Company>(`/workspaces/${wsId}/companies`, body);
  },
  update(wsId: string, id: string, body: UpdateCompanyBody): Promise<Company> {
    return patch<Company>(`/workspaces/${wsId}/companies/${id}`, body);
  },
  archive(wsId: string, id: string): Promise<void> {
    return post<void>(`/workspaces/${wsId}/companies/${id}/archive`);
  },
  restore(wsId: string, id: string): Promise<void> {
    return post<void>(`/workspaces/${wsId}/companies/${id}/restore`);
  },
  del(wsId: string, id: string): Promise<void> {
    return del<void>(`/workspaces/${wsId}/companies/${id}`);
  },
};
