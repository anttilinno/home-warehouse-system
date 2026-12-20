import { useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import {
  BevelButton,
  PixelIcon,
  RetroBadge,
  RetroEmptyState,
  RetroConfirmDialog,
} from "@/components/retro";
import type { Company } from "@/lib/api/companies";
import { useCompaniesQuery, useCompanyMutations } from "../hooks/useCompanies";
import { CompanyFormDialog } from "./CompanyFormDialog";
import { TaxonomyTabState } from "./TaxonomyTabState";

// F4 — the Companies tab: flat CRUD list of workspace companies/brands, same
// row anatomy + archive/restore/delete cues as LabelsTab. Items still carry a
// free-text brand (no company_id), so this is a reference list only.

const isHttpUrl = (s: string) => /^https?:\/\//i.test(s);

export function CompaniesTab() {
  const { t } = useLingui();
  const { rows, isLoading, isError, refetch } = useCompaniesQuery();
  const { archive, restore, del } = useCompanyMutations();
  const archiveCompany = archive.mutate;
  const restoreCompany = restore.mutate;
  const deleteCompany = del.mutate;

  const [form, setForm] = useState<{ open: boolean; company: Company | null }>({
    open: false,
    company: null,
  });
  const [deleteTarget, setDeleteTarget] = useState<Company | null>(null);

  const openCreate = () => setForm({ open: true, company: null });

  function confirmDelete() {
    if (!deleteTarget) return;
    deleteCompany({ id: deleteTarget.id, name: deleteTarget.name });
    setDeleteTarget(null);
  }

  return (
    <TaxonomyTabState
      isError={isError}
      isLoading={isLoading}
      errorTitle={<Trans>COULDN'T LOAD COMPANIES</Trans>}
      onRetry={() => refetch()}
    >
      <div className="flex flex-col gap-sp-3">
        <div className="flex items-center">
          <BevelButton variant="mint" onClick={openCreate}>
            <PixelIcon name="plus" size={16} /> <Trans>ADD COMPANY</Trans>
          </BevelButton>
        </div>

        {rows.length === 0 ? (
          <RetroEmptyState
            eyebrow={<Trans>Companies</Trans>}
            glyph="tool-case"
            heading={<Trans>NO COMPANIES YET</Trans>}
            body={
              <Trans>
                Keep track of the brands and manufacturers behind your items.
              </Trans>
            }
            action={{
              label: (
                <>
                  <PixelIcon name="plus" size={16} /> <Trans>ADD COMPANY</Trans>
                </>
              ),
              onClick: openCreate,
            }}
          />
        ) : (
          <ul className="flex flex-col gap-px border-2 border-border-ink bg-border-ink">
            {rows.map((c) => (
              <li
                key={c.id}
                className={`flex items-center gap-sp-3 bg-bg-panel px-sp-3 py-sp-2 ${
                  c.is_archived ? "text-fg-muted" : ""
                }`}
              >
                <span className="text-14 font-semibold text-fg-ink">
                  {c.name}
                </span>
                {c.website &&
                  (isHttpUrl(c.website) ? (
                    <a
                      href={c.website}
                      target="_blank"
                      rel="noreferrer"
                      className="truncate text-13 text-fg-muted underline"
                    >
                      {c.website}
                    </a>
                  ) : (
                    <span className="truncate text-13 text-fg-muted">
                      {c.website}
                    </span>
                  ))}
                {c.is_archived && (
                  <RetroBadge variant="neutral">
                    <Trans>ARCHIVED</Trans>
                  </RetroBadge>
                )}

                <span className="ml-auto flex flex-none items-center gap-sp-2">
                  {c.is_archived ? (
                    <BevelButton
                      variant="mint"
                      onClick={() => restoreCompany({ id: c.id, name: c.name })}
                    >
                      <Trans>RESTORE</Trans>
                    </BevelButton>
                  ) : (
                    <>
                      <BevelButton
                        variant="neutral"
                        aria-label={t`Edit ${c.name}`}
                        title={t`Edit ${c.name}`}
                        onClick={() => setForm({ open: true, company: c })}
                      >
                        <Trans>EDIT</Trans>
                      </BevelButton>
                      <BevelButton
                        variant="neutral"
                        aria-label={t`Archive ${c.name}`}
                        title={t`Archive ${c.name}`}
                        onClick={() =>
                          archiveCompany({ id: c.id, name: c.name })
                        }
                      >
                        <span aria-hidden="true">
                          <PixelIcon name="minus-box" size={16} />
                        </span>
                      </BevelButton>
                    </>
                  )}
                  <BevelButton
                    variant="danger"
                    aria-label={t`Delete ${c.name}`}
                    title={t`Delete ${c.name}`}
                    onClick={() => setDeleteTarget(c)}
                  >
                    <span aria-hidden="true">⌫</span>
                  </BevelButton>
                </span>
              </li>
            ))}
          </ul>
        )}

        <CompanyFormDialog
          open={form.open}
          company={form.company}
          onClose={() => setForm({ open: false, company: null })}
        />

        <RetroConfirmDialog
          open={deleteTarget !== null}
          title={<Trans>DELETE COMPANY?</Trans>}
          titlebarVariant="pink"
          confirmVariant="danger"
          confirmLabel={<Trans>DELETE</Trans>}
          cancelLabel={<Trans>Cancel</Trans>}
          onConfirm={confirmDelete}
          onCancel={() => setDeleteTarget(null)}
          onClose={() => setDeleteTarget(null)}
        >
          <span>
            {t`Delete "${deleteTarget?.name ?? ""}"? This can't be undone.`}
          </span>
        </RetroConfirmDialog>
      </div>
    </TaxonomyTabState>
  );
}
