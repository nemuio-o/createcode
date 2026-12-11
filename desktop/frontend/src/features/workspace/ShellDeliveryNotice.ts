import { useI18n } from "../../i18n";
import { createElement, useState, useSyncExternalStore } from "react";
import { unknownDeliveryLedger } from "./safety.ts";

export function useUnknownDelivery(identity: string) {
  const ledger = unknownDeliveryLedger();
  return useSyncExternalStore(
    ledger.subscribe,
    () => ledger.get(identity),
    () => null,
  );
}

export function useShellInputBlocked(identity: string) {
  return !!useUnknownDelivery(identity);
}

export function ShellDeliveryNotice({
  identity,
  unavailable = false,
  terminalLabel = "",
}: {
  identity: string;
  unavailable?: boolean;
  terminalLabel?: string;
}) {
  const { t } = useI18n();
  const ledger = unknownDeliveryLedger();
  const delivery = useUnknownDelivery(identity);
  const [confirming, setConfirming] = useState(false);
  if (!delivery) return null;
  return createElement(
    "div",
    { className: "field-error", role: "alert" },
    createElement(
      "p",
      null,
      unavailable
        ? t(`Input delivery to unavailable Shell ${terminalLabel} is still unknown; it may have run. No completion is assumed.`, `利用できないシェル ${terminalLabel} への入力が届いたか不明です。実行された可能性があり、完了したとは判断できません。`)
        : t(`Input delivery to this shell is unknown and may have executed. Inspect this terminal's output before resuming.`, `このシェルへの入力が届いたか不明です。実行された可能性があるため、再開前に出力を確認してください。`),
    ),
    delivery.queuedDiscarded
      ? createElement(
          "p",
          null,
          t("Additional queued input was discarded and was not sent.", "追加で待機していた入力は破棄され、送信されませんでした。"),
        )
      : null,
    createElement(
      "p",
      null,
      t(`This device keeps the delivery ID until ${unavailable ? "it is dismissed" : "you confirm after checking output"}${delivery.serverState ? ` · server record: ${delivery.serverState}` : ""}. ${unavailable ? "Dismissing removes the local record only; that Shell cannot receive input." : "Clearing this app's browser data removes the local safeguard."}`, `この端末は${unavailable ? "記録を消す" : "出力を確認して承認する"}まで送信IDを保持します${delivery.serverState ? ` · サーバー記録: ${delivery.serverState}` : ""}。${unavailable ? "削除されるのは端末内の記録のみです。このシェルには入力できません。" : "このアプリのブラウザーデータを消去すると、端末内の保護記録も削除されます。"}`),
    ),
    createElement(
      "button",
      {
        className: "secondary",
        onClick: () => {
          if (unavailable && !confirming) {
            setConfirming(true);
            return;
          }
          ledger.acknowledge(identity);
        },
      },
      unavailable
        ? confirming
          ? t("Confirm dismiss; delivery stays unknown", "記録の削除を確認（送信結果は不明のまま）")
          : t("Dismiss; this Shell no longer exists", "記録を削除（このシェルは存在しません）")
        : t("I checked terminal output; resume input", "出力を確認したので入力を再開"),
    ),
  );
}
