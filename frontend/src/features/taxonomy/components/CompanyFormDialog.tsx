import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { Trans, useLingui } from "@lingui/react/macro";
import {
  RetroDialog,
  BevelButton,
  RetroInput,
  RetroTextarea,
} from "@/components/retro";
import type { Company, CreateCompanyBody } from "@/lib/api/companies";
import { formErrorMessage } from "@/lib/formError";
import { companySchema, type CompanyFormInput } from "../schema";
import { useCompanyMutations } from "../hooks/useCompanies";
import { DiscardChangesDialog, FormRootError } from "./TaxonomyDialogForm";
import { NameField } from "./TaxonomyFormFields";

// F4 — inline company create/edit dialog (mirrors LabelFormDialog): name,
// optional website + notes. Create omits blanks; edit sends them so a field
// can be cleared.

export interface CompanyFormDialogProps {
  open: boolean;
  company?: Company | null;
  onClose: () => void;
}

const EMPTY: CompanyFormInput = { name: "", website: "", notes: "" };

export function CompanyFormDialog({
  open,
  company,
  onClose,
}: Readonly<CompanyFormDialogProps>) {
  const { t } = useLingui();
  const { create, update } = useCompanyMutations();
  const createCompany = create.mutateAsync;
  const updateCompany = update.mutateAsync;

  const {
    register,
    handleSubmit,
    reset,
    setError,
    formState: { errors, isDirty, isSubmitting },
  } = useForm<CompanyFormInput>({
    resolver: zodResolver(companySchema),
    defaultValues: EMPTY,
  });

  useEffect(() => {
    if (!open) return;
    reset(
      company
        ? {
            name: company.name,
            website: company.website ?? "",
            notes: company.notes ?? "",
          }
        : EMPTY,
    );
  }, [open, company, reset]);

  const [discardOpen, setDiscardOpen] = useState(false);

  function attemptClose() {
    if (isDirty) setDiscardOpen(true);
    else onClose();
  }

  async function onSubmit(raw: CompanyFormInput) {
    const v = companySchema.parse(raw);
    try {
      if (company) {
        await updateCompany({
          id: company.id,
          body: { name: v.name, website: v.website, notes: v.notes },
        });
      } else {
        const body: CreateCompanyBody = { name: v.name };
        if (v.website) body.website = v.website;
        if (v.notes) body.notes = v.notes;
        await createCompany(body);
      }
      onClose();
    } catch (err) {
      setError("root", {
        message: formErrorMessage(err, t`Couldn't save this company.`),
      });
    }
  }

  return (
    <>
      <RetroDialog
        open={open}
        onClose={attemptClose}
        title={company ? t`EDIT COMPANY` : t`NEW COMPANY`}
        titlebarVariant="blue"
        footer={
          <>
            <BevelButton type="button" variant="neutral" onClick={attemptClose}>
              <Trans>Cancel</Trans>
            </BevelButton>
            <BevelButton
              type="submit"
              form="company-form"
              variant="primary"
              disabled={isSubmitting}
            >
              {company ? t`Save changes` : t`Save company`}
            </BevelButton>
          </>
        }
      >
        <form
          id="company-form"
          onSubmit={handleSubmit(onSubmit)}
          noValidate
          className="flex flex-col gap-sp-4"
        >
          <FormRootError message={errors.root?.message} />
          <NameField register={register("name")} error={errors.name?.message} />
          <RetroInput
            label={<Trans>Website</Trans>}
            type="url"
            inputMode="url"
            error={errors.website?.message}
            {...register("website")}
          />
          <RetroTextarea
            label={<Trans>Notes</Trans>}
            error={errors.notes?.message}
            {...register("notes")}
          />
        </form>
      </RetroDialog>

      <DiscardChangesDialog
        open={discardOpen}
        onConfirm={() => {
          setDiscardOpen(false);
          onClose();
        }}
        onCancel={() => setDiscardOpen(false)}
      />
    </>
  );
}
