import { useMemo } from "react";
import { useI18n } from "../../i18n";
import { modelGroupOf } from "./ModelPicker";
import type { ModelChoice } from "./ModelPicker";
import { plainModelID } from "../settings/modelSettings";

/** The options of a model select; grouped by provider once more than one is connected. */
export function ModelOptions({ models, selected = "" }: { models: ModelChoice[]; selected?: string }) {
  const { t } = useI18n();
  const providers = useMemo(() => [...new Set(models.map((model) => model.providerName || ""))], [models]);
  const groupOf = useMemo(() => modelGroupOf(models), [models]);
  const option = (model: ModelChoice, detail: string) => <option key={model.id} value={model.id}>{[model.name, detail, model.vision && t("Vision", "画像対応"), model.free && t("Free", "無料")].filter(Boolean).join(" · ")}</option>;
  // A removed provider leaves its model on a thread: say so instead of showing the first option.
  const missing = selected && models.length > 0 && !models.some((model) => model.id === selected) ? <option value={selected}>{`${plainModelID(selected)} · ${t("Not in the list", "一覧にありません")}`}</option> : null;
  if (providers.length < 2) return <>{missing}{models.map((model) => option(model, groupOf(model)))}</>;
  return <>{missing}{providers.map((provider) => <optgroup key={provider} label={provider}>{models.filter((model) => (model.providerName || "") === provider).map((model) => option(model, ""))}</optgroup>)}</>;
}
