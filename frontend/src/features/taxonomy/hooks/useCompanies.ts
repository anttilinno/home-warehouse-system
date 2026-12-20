import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useLingui } from "@lingui/react/macro";
import {
  companiesApi,
  type Company,
  type CreateCompanyBody,
} from "@/lib/api/companies";
import { retroToast } from "@/components/retro";
import { toastWriteError } from "@/lib/formError";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { useTaxonomyListQuery } from "./useTaxonomyListQuery";

// F4 — companies/brands list + write surface. Same shape as the label hooks:
// PLAIN ["companies", wsId] key, every write PREFIX-invalidates it (the SSE
// "company" row in invalidationMap covers other tabs/devices).

export function useCompaniesQuery() {
  return useTaxonomyListQuery<Company>("companies", (wsId) =>
    companiesApi.list(wsId),
  );
}

export interface CompanyNameArg {
  id: string;
  name: string;
}

export function useCompanyMutations() {
  const { currentWorkspaceId: wsId } = useWorkspace();
  const qc = useQueryClient();
  const { t } = useLingui();
  const ws = wsId as string;

  const invalidate = () =>
    qc.invalidateQueries({ queryKey: ["companies", ws] });

  const create = useMutation({
    mutationFn: (b: CreateCompanyBody) => companiesApi.create(ws, b),
    onSuccess: (c) => {
      invalidate();
      retroToast.success(t`${c.name} created.`);
    },
    onError: (err) => toastWriteError(err, t`Couldn't save this company.`),
  });

  const update = useMutation({
    mutationFn: (a: { id: string; body: CreateCompanyBody }) =>
      companiesApi.update(ws, a.id, a.body),
    onSuccess: () => {
      invalidate();
      retroToast.success(t`Changes saved.`);
    },
    onError: (err) => toastWriteError(err, t`Couldn't save this company.`),
  });

  const archive = useMutation({
    mutationFn: (a: CompanyNameArg) => companiesApi.archive(ws, a.id),
    onSuccess: (_d, a) => {
      invalidate();
      retroToast.success(t`${a.name} archived.`);
    },
    onError: (err) => toastWriteError(err, t`Couldn't archive this company.`),
  });

  const restore = useMutation({
    mutationFn: (a: CompanyNameArg) => companiesApi.restore(ws, a.id),
    onSuccess: (_d, a) => {
      invalidate();
      retroToast.success(t`${a.name} restored.`);
    },
    onError: (err) => toastWriteError(err, t`Couldn't restore this company.`),
  });

  const del = useMutation({
    mutationFn: (a: CompanyNameArg) => companiesApi.del(ws, a.id),
    onSuccess: (_d, a) => {
      invalidate();
      retroToast.success(t`${a.name} deleted.`);
    },
    onError: (err) => toastWriteError(err, t`Couldn't delete this company.`),
  });

  return { create, update, archive, restore, del };
}
