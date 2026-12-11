import { ArrowUp, RefreshCw, Square } from "lucide-react";
import { useDelayedFlag } from "../app/useDelayedFlag";

type Props = {
  state: "idle" | "sending" | "running";
  label: string;
  stopLabel: string;
  title?: string;
  disabled?: boolean;
  onSend: () => void;
  onStop: () => void;
};

export function SendButton({ state, label, stopLabel, title, disabled = false, onSend, onStop }: Props) {
  // A send that returns within 400ms keeps the arrow; only slower sends spin.
  const slowSend = useDelayedFlag(state === "sending");
  if (state === "sending") {
    return (
      <button type="button" className="send" disabled aria-label={label} aria-busy="true">
        {slowSend ? <RefreshCw size={16} className="spinning" aria-hidden="true" /> : <ArrowUp size={18} aria-hidden="true" />}
      </button>
    );
  }
  // While a run works and the draft is empty, the button stops the run. It
  // always shows the stop square (touch has no hover), ringed in the running
  // colour; the spinner is only for "sending".
  if (state === "running") {
    return (
      <button type="button" className="send is-running" aria-label={stopLabel} title={stopLabel} onClick={onStop}>
        <Square className="send-stop" fill="currentColor" size={12} aria-hidden="true" />
      </button>
    );
  }
  return (
    <button type="button" className="send" aria-label={label} title={title} disabled={disabled} onClick={onSend}>
      <ArrowUp size={18} aria-hidden="true" />
    </button>
  );
}
