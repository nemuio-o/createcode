import { request } from "../../api";

export type ModelEntry = { id: string; name: string; group: string; free: boolean; vision: boolean; provider?: string; providerName?: string; contextWindow?: number };
export type EditableSetting = "model" | "baseURL" | "budgetTokens" | "budgetSteps" | "maxConcurrency";
export type UserConfig = Partial<Record<EditableSetting, string | null>>;
export type Settings = { baseURL: string; model: string; profile: string; apiKeySet: boolean; keyNeeded?: boolean; maxConcurrency?: number; budgetTokens?: number; budgetSteps?: number; configSources?: Record<string, string>; userConfig?: UserConfig; canEditUserConfig?: boolean; etag?: string };
export type SettingsDraft = Record<EditableSetting, string>;
export type ProviderChoice = { id: string; name: string; baseURL: string; model: string; modelName: string; keyURL?: string; keyConfigured: boolean; protocol?: string; custom?: boolean; connected?: boolean };
export type CustomProviderInput = { name: string; baseURL: string; protocol: "openai" | "anthropic"; apiKey?: string };

export const editableSettingFields: Array<{ key: EditableSetting; label: [string, string]; type: "text" | "url" | "number"; min?: number; help: [string, string] }> = [
  { key: "model", label: ["Model ID", "モデルID"], type: "text", help: ["Used for the next request unless a project, profile, or environment setting overrides it.", "プロジェクト・プロファイル・環境変数による上書きがなければ、次の要求から使います。"] },
  { key: "baseURL", label: ["Provider endpoint", "プロバイダー接続先"], type: "url", help: ["Credentials and query strings are rejected. Store credentials in environment variables.", "資格情報とクエリ文字列は保存できません。認証情報は環境変数に設定してください。"] },
  { key: "budgetTokens", label: ["Token stop threshold", "トークン停止しきい値"], type: "number", min: 0, help: ["0 disables the token threshold. Changes apply to the next request.", "0はトークン上限なしです。次の要求から反映します。"] },
  { key: "budgetSteps", label: ["Tool and turn limit", "ツール実行・ターン上限"], type: "number", min: 0, help: ["0 uses the task-size default. Changes apply to the next request.", "0はタスクサイズ別の既定値です。次の要求から反映します。"] },
  { key: "maxConcurrency", label: ["Maximum concurrent runs", "最大同時実行数"], type: "number", min: 1, help: ["Requires a server restart to take effect.", "反映にはサーバーの再起動が必要です。"] },
];

export function settingsDraft(settings: Settings): SettingsDraft {
  const source = settings.userConfig || {};
  const rawBaseURL = source.baseURL || "";
  return {
    model: source.model || "",
    baseURL: /redacted/i.test(rawBaseURL) ? "" : rawBaseURL,
    budgetTokens: source.budgetTokens || "",
    budgetSteps: source.budgetSteps || "",
    maxConcurrency: source.maxConcurrency || "",
  };
}

export function headerValue(headers: Record<string, string>, wanted: string) {
  return Object.entries(headers).find(([name]) => name.toLowerCase() === wanted.toLowerCase())?.[1] || "";
}

export function parseModels(value: unknown): ModelEntry[] {
  if (!value || typeof value !== "object" || !Array.isArray((value as { items?: unknown }).items)) throw new Error("The server returned an invalid model catalog.");
  const items = (value as { items: unknown[] }).items;
  if (items.some((item) => !item || typeof item !== "object" || typeof (item as ModelEntry).id !== "string" || typeof (item as ModelEntry).name !== "string" || typeof (item as ModelEntry).group !== "string" || typeof (item as ModelEntry).free !== "boolean")) throw new Error("The server returned an invalid model catalog.");
  return items as ModelEntry[];
}

export function safeProviderHost(baseURL: string) {
  try {
    const parsed = new URL(baseURL);
    return parsed.protocol === "https:" || parsed.protocol === "http:" ? parsed.host : "Configured endpoint";
  } catch {
    return "Configured endpoint";
  }
}

export function configSourceLabel(source: string | undefined, language: "en" | "ja") {
  const labels: Record<string, [string, string]> = {
    environment: ["Environment variable", "環境変数"],
    "project profile": ["Server launch folder profile", "サーバー起動フォルダーのプロファイル"],
    "user profile": ["User profile", "ユーザーのプロファイル"],
    project: ["Server launch folder config", "サーバー起動フォルダーの設定"],
    user: ["User config", "ユーザー設定"],
    default: ["Built-in default", "組み込みの既定値"],
  };
  if (!source) return "";
  return labels[source]?.[language === "ja" ? 1 : 0] ?? (language === "ja" ? "サーバーが返した設定元" : "Server-reported source");
}

export function configOverrideAction(field: "endpoint" | "model", source: string | undefined, language: "en" | "ja") {
  const key = field === "endpoint" ? "base_url" : "model";
  const env = field === "endpoint" ? "CREATECODE_BASE_URL" : "CREATECODE_MODEL";
  if (source === "environment") {
    return language === "ja"
      ? `サーバーの起動環境にある ${env} を変更または削除し、CreateCodeサーバーを再起動してください。`
      : `Change or remove ${env} in the server's launch environment, then restart the CreateCode server.`;
  }
  if (source === "project" || source === "project profile") {
    const profile = source === "project profile" ? `profile.<active profile>.${key}` : key;
    return language === "ja"
      ? `サーバーの起動時作業フォルダー内にある .createcode/config を開き、${profile} を変更または削除してください。`
      : `Open .createcode/config in the server's launch workspace and change or remove ${profile}.`;
  }
  if (source === "user profile") {
    return language === "ja"
      ? `ユーザー設定ファイル（通常は ~/.createcode/config）にある profile.<active profile>.${key} を変更または削除してください。`
      : `Change or remove profile.<active profile>.${key} in the user config file (usually ~/.createcode/config).`;
  }
  if (source === "user") {
    return language === "ja"
      ? `設定 > モデル > 接続先と上限 で${field === "endpoint" ? "接続先" : "既定モデル"}を変更またはリセットしてください。`
      : `Change or reset ${field} in Settings > Models > Endpoint and limits.`;
  }
  return language === "ja" ? "有効な設定元を確認し、その設定を変更してください。" : "Check the active configuration source and change that setting.";
}

export function providerError(error: unknown, language: "en" | "ja") {
  const message = error instanceof Error ? error.message : String(error);
  const status = message.match(/models endpoint returned (\d{3})/i)?.[1];
  if (status === "401") return language === "ja" ? "プロバイダーで認証が拒否されました（HTTP 401）。キーが正しいか確認してください。" : "The provider rejected authentication (HTTP 401). Check that the key is correct.";
  if (status === "403") return language === "ja" ? "プロバイダーでアクセスが拒否されました（HTTP 403）。モデルの権限を確認してください。" : "The provider denied access (HTTP 403). Check the account's model permissions.";
  if (status) return language === "ja" ? `モデル取得先がHTTP ${status}を返しました。` : `The provider model endpoint returned HTTP ${status}.`;
  return language === "ja" ? `プロバイダーを確認できませんでした: ${message}` : `The provider could not be checked: ${message}`;
}

/** Reads a provider check. A refusal by the provider is an answer, not a failed request. */
export function readProviderCheck(response: unknown, language: "en" | "ja"): ProviderCheck {
  const { ok, ids, providerStatus } = (response ?? {}) as { ok?: unknown; ids?: unknown; providerStatus?: unknown };
  if (ok === false) {
    if (!providerStatus) return { state: "failed", message: language === "ja" ? "プロバイダーから応答がありません。ネットワークを確認して、もう一度お試しください。" : "The provider did not answer. Check the network and try again." };
    return { state: providerStatus === 401 || providerStatus === 403 ? "rejected" : "failed", message: providerError(new Error(`models endpoint returned ${providerStatus}`), language) };
  }
  if (!Array.isArray(ids) || ids.some((item) => typeof item !== "string")) throw new Error("The provider returned an invalid model list.");
  const { models, keyVerified } = response as { models?: unknown; keyVerified?: unknown };
  const facts = Array.isArray(models) ? models.filter((item): item is ListedModel => !!item && typeof item.id === "string") : [];
  return { state: "ok", ids: ids as string[], models: facts, keyVerified: keyVerified !== false, at: new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) };
}

export async function readSettings(signal?: AbortSignal): Promise<Settings> {
  return parseSettings(await request("/settings", "GET", undefined, undefined, signal));
}

export function parseSettings(response: { body: string; headers: Record<string, string> }): Settings {
  const settings = JSON.parse(response.body) as Settings;
  settings.etag = headerValue(response.headers, "ETag");
  return settings;
}

export function isOverridden(source: string | undefined) {
  return !!source && source !== "user" && source !== "default";
}

export function sameEndpoint(a: string, b: string) {
  return a.replace(/\/+$/, "") === b.replace(/\/+$/, "");
}

export function parseProviders(value: unknown): ProviderChoice[] {
  const items = (value as { items?: unknown } | null)?.items;
  const valid = Array.isArray(items) && items.every((item) => item && ["id", "name", "baseURL", "model", "modelName"].every((key) => typeof item[key] === "string") && (item.keyURL === undefined || typeof item.keyURL === "string") && typeof item.keyConfigured === "boolean");
  if (!valid) throw new Error("The server returned an invalid provider list.");
  return items as ProviderChoice[];
}

/** What a provider says about one of its models. */
export type ListedModel = { id: string; name?: string; vision?: boolean; free?: boolean; contextWindow?: number };

/** Models of a provider that is not the default carry its id: "openrouter::vendor/model". */
export function plainModelID(id: string) {
  const split = id.indexOf("::");
  return split < 0 ? id : id.slice(split + 2);
}

/** 1048576 → "1M", 200000 → "200K". Empty when unknown. */
export function contextLabel(tokens?: number) {
  if (!tokens || tokens < 1000) return "";
  const short = (value: number, unit: string) => `${Number(value.toFixed(value < 10 ? 1 : 0))}${unit}`;
  return tokens >= 1_000_000 ? short(tokens / (tokens % 1_000_000 ? 1_048_576 : 1_000_000), "M") : short(tokens / (tokens % 1000 ? 1024 : 1000), "K");
}

/** What the last check of a provider said. Absent = not checked in this visit. */
export type ProviderCheck =
  | { state: "checking" }
  | { state: "ok"; ids: string[]; models: ListedModel[]; /** False when the provider lists its models to anyone, so the key is still unproven. */ keyVerified: boolean; at: string }
  | { state: "rejected" | "failed"; message: string };

/** The endpoint in use when it is none of the listed providers. */
export const CUSTOM_PROVIDER = "custom";
