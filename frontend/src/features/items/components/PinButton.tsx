import { Trans } from "@lingui/react/macro";
import { BevelButton } from "@/components/retro";

// F1 — the item detail titlebar pin toggle (pressed = pinned).
export function PinButton({
  pinned,
  onToggle,
}: Readonly<{ pinned: boolean; onToggle: () => void }>) {
  return (
    <BevelButton
      aria-pressed={pinned}
      className="!px-[8px] !py-[2px] !text-11"
      onClick={onToggle}
    >
      <span aria-hidden="true">{pinned ? "★" : "☆"}</span> <Trans>PIN</Trans>
    </BevelButton>
  );
}
