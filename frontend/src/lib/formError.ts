import { msg } from "@lingui/core/macro";
import { HttpError, PendingApprovalError } from "@/lib/api";
import { i18n } from "@/lib/i18n";
import { retroToast } from "@/components/retro";

// Form submit catch blocks used to collapse every failure into one generic
// "Couldn't save this X." — which hid the actionable 4xx reasons the backend
// already sends (e.g. "short code already exists" on a duplicate QR label).
//
// 4xx detail is written for the user, so it is shown verbatim. 5xx bodies and
// network/parse failures are not, so those keep the generic fallback. 401 never
// reaches here (api.ts refreshes / redirects). A write queued for approval
// (PendingApprovalError) says so.
export function formErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof PendingApprovalError) return pendingApprovalMessage();
  if (err instanceof HttpError && err.status >= 400 && err.status < 500) {
    return err.message || fallback;
  }
  return fallback;
}

function pendingApprovalMessage(): string {
  return i18n._(msg`Sent for approval — an admin will review it.`);
}

export function toastPendingApproval(): void {
  retroToast.info(pendingApprovalMessage());
}

// The onError toast of a write: a member's write queued for approval is not a
// failure, so it gets the "sent for approval" info toast instead of message.
export function toastWriteError(err: unknown, message: string): void {
  if (err instanceof PendingApprovalError) {
    toastPendingApproval();
    return;
  }
  retroToast.error(message);
}
