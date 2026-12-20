import { type ReactNode, useEffect, useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { settingsApi } from "@/lib/api/settings";
import { pushApi, pushSupported } from "@/lib/api/push";
import type { User } from "@/lib/types";
import {
  BevelButton,
  RetroCheckbox,
  Window,
  retroToast,
} from "@/components/retro";

// Phase 12 Plan 04 — SETT-07. Notification preferences over the free-form
// notification_preferences map[string]bool. Two contracts to honor:
//  - Opt-out default: an ABSENT key reads as ON (matches the job-side
//    prefEnabled default-true behavior).
//  - Wholesale replace (Pitfall 2): save sends the FULL five-key map, never a
//    partial — the backend replaces the map outright.
// RetroCheckbox is the contract (there is NO toggle atom).

// The five keys verified against backend jobs + the SSE notification_type enum
// (UI-SPEC §7). Order = display order.
const NOTIFICATION_KEYS = [
  "loan_alerts",
  "expiry_alerts",
  "maintenance_alerts",
  "low_stock",
  "workspace_activity",
] as const;

type NotificationKey = (typeof NOTIFICATION_KEYS)[number];
type PrefMap = Record<NotificationKey, boolean>;

function buildState(prefs: Record<string, boolean> | undefined): PrefMap {
  // Opt-out: absent key → true.
  return NOTIFICATION_KEYS.reduce((acc, key) => {
    acc[key] = prefs?.[key] ?? true;
    return acc;
  }, {} as PrefMap);
}

// Web push for THIS device: an immediate action, not part of the Save map
// (subscriptions are per-browser, preferences are per-user). The checkboxes
// above still decide WHICH alerts are pushed.
function PushSection() {
  const { t } = useLingui();
  const queryClient = useQueryClient();
  const supported = pushSupported();

  const status = useQuery({
    queryKey: ["push", "status"],
    queryFn: () => pushApi.getStatus(),
    enabled: supported,
  });
  const device = useQuery({
    queryKey: ["push", "device"],
    queryFn: () => pushApi.currentSubscription(),
    enabled: supported,
  });

  const isOn = Boolean(device.data);
  const vapidKey = status.data?.vapid_public_key;

  const mutation = useMutation({
    mutationFn: async () => {
      if (isOn) {
        await pushApi.disable();
        return "off" as const;
      }
      return pushApi.enable(vapidKey ?? "");
    },
    onSuccess: (result) => {
      queryClient.invalidateQueries({ queryKey: ["push"] });
      if (result === "ok") retroToast.success(t`Push notifications on.`);
      else if (result === "off") retroToast.success(t`Push notifications off.`);
      else if (result === "denied")
        retroToast.error(t`Notifications are blocked for this site.`);
      else
        retroToast.error(
          t`Push needs the installed app. Reload the page and try again.`,
        );
    },
    onError: () =>
      retroToast.error(t`Could not change push notifications. Try again.`),
  });

  let hint: ReactNode = null;
  if (!supported) {
    hint = <Trans>This browser does not support push notifications.</Trans>;
  } else if (status.isSuccess && !vapidKey) {
    hint = <Trans>Push notifications are not set up on this server.</Trans>;
  }

  return (
    <div className="grid gap-sp-2 border-t border-border-ink pt-sp-4">
      <p className="text-14 text-fg-ink">
        <span className="font-bold">
          <Trans>Push notifications on this device</Trans>
        </span>{" "}
        <span className="text-fg-muted">
          {isOn ? <Trans>(on)</Trans> : <Trans>(off)</Trans>}
        </span>
      </p>
      {hint ? <p className="text-14 text-fg-muted">{hint}</p> : null}
      <div>
        <BevelButton
          type="button"
          disabled={
            !supported || !vapidKey || device.isPending || mutation.isPending
          }
          onClick={() => mutation.mutate()}
        >
          {isOn ? <Trans>Turn off push</Trans> : <Trans>Turn on push</Trans>}
        </BevelButton>
      </div>
    </div>
  );
}

export function NotificationsPage() {
  const { t } = useLingui();
  const queryClient = useQueryClient();

  const me = useQuery({
    queryKey: ["me"],
    queryFn: () => settingsApi.getMe(),
  });

  const [state, setState] = useState<PrefMap>(() =>
    buildState(me.data?.notification_preferences),
  );

  // Re-baseline local checkbox state once ME resolves (the initial render runs
  // before the query has data).
  useEffect(() => {
    if (me.data) setState(buildState(me.data.notification_preferences));
  }, [me.data]);

  const mutation = useMutation({
    mutationFn: (fullMap: PrefMap) =>
      // Send the WHOLE map — wholesale replace (Pitfall 2).
      settingsApi.updatePreferences({ notification_preferences: fullMap }),
    onSuccess: (_user: User) => {
      queryClient.invalidateQueries({ queryKey: ["me"] });
      retroToast.success(t`Notification settings saved.`);
    },
  });

  const toggle = (key: NotificationKey) =>
    setState((prev) => ({ ...prev, [key]: !prev[key] }));

  return (
    <Window
      title={<Trans>Notifications</Trans>}
      bodyClassName="grid gap-sp-4 p-sp-4"
    >
      <p className="text-14 text-fg-ink">
        <Trans>Email & in-app alerts for:</Trans>
      </p>

      <div className="grid gap-sp-3">
        <RetroCheckbox
          checked={state.loan_alerts}
          onChange={() => toggle("loan_alerts")}
          label={
            <span>
              <span className="font-bold">
                <Trans>Loan reminders</Trans>
              </span>{" "}
              <span className="text-fg-muted">
                <Trans>(due soon, overdue)</Trans>
              </span>
            </span>
          }
        />
        <RetroCheckbox
          checked={state.expiry_alerts}
          onChange={() => toggle("expiry_alerts")}
          label={
            <span>
              <span className="font-bold">
                <Trans>Expiry alerts</Trans>
              </span>{" "}
              <span className="text-fg-muted">
                <Trans>(items expiring)</Trans>
              </span>
            </span>
          }
        />
        <RetroCheckbox
          checked={state.maintenance_alerts}
          onChange={() => toggle("maintenance_alerts")}
          label={
            <span>
              <span className="font-bold">
                <Trans>Maintenance alerts</Trans>
              </span>{" "}
              <span className="text-fg-muted">
                <Trans>(service due)</Trans>
              </span>
            </span>
          }
        />
        <RetroCheckbox
          checked={state.low_stock}
          onChange={() => toggle("low_stock")}
          label={
            <span className="font-bold">
              <Trans>Low stock</Trans>
            </span>
          }
        />
        <RetroCheckbox
          checked={state.workspace_activity}
          onChange={() => toggle("workspace_activity")}
          label={
            <span>
              <span className="font-bold">
                <Trans>Workspace activity</Trans>
              </span>{" "}
              <span className="text-fg-muted">
                <Trans>(invites, joins)</Trans>
              </span>
            </span>
          }
        />
      </div>

      <div className="flex justify-end">
        <BevelButton
          type="button"
          variant="primary"
          disabled={me.isPending || mutation.isPending}
          onClick={() => mutation.mutate(state)}
        >
          <Trans>Save changes</Trans>
        </BevelButton>
      </div>

      <PushSection />
    </Window>
  );
}
