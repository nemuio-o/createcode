import { useCallback, useEffect, useState } from "react";
import { APIError } from "../../api";
import { loadBehaviourSettings, saveBehaviourSettings, type SettingsSnapshot } from "./behaviourClient";
import type { BehaviourSettings } from "./behaviourModel";

export type BehaviourSettingsState = {
  snapshot?: SettingsSnapshot;
  loading: boolean;
  loadError: string;
  saving: boolean;
  saveError: string;
  notice: string;
  conflict: boolean;
  canEdit: boolean;
  reload: () => void;
  save: (changes: Partial<BehaviourSettings>) => Promise<boolean>;
};

function messageOf(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

function canEditFrom(raw: unknown) {
  return !raw || typeof raw !== "object" || (raw as { canEditUserConfig?: unknown }).canEditUserConfig !== false;
}

/**
 * Loads GET /api/v1/settings for one workspace and saves behaviour fields with
 * If-Match. Each settings screen owns its own copy so a save on one screen
 * never silently overwrites another's edits; conflicts reload the latest
 * values and leave the user's draft in place.
 */
export function useBehaviourSettings(cwd: string): BehaviourSettingsState {
  const [snapshot, setSnapshot] = useState<SettingsSnapshot>();
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState("");
  const [notice, setNotice] = useState("");
  const [conflict, setConflict] = useState(false);
  const [refresh, setRefresh] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    let current = true;
    setLoading(true);
    setLoadError("");
    loadBehaviourSettings(cwd, controller.signal)
      .then((value) => { if (current) { setSnapshot(value); setConflict(false); } })
      .catch((reason: unknown) => { if (current) setLoadError(messageOf(reason)); })
      .finally(() => { if (current) setLoading(false); });
    return () => { current = false; controller.abort(); };
  }, [cwd, refresh]);

  const save = useCallback(async (changes: Partial<BehaviourSettings>) => {
    if (!snapshot || saving) return false;
    setSaving(true);
    setSaveError("");
    setNotice("");
    try {
      const outcome = await saveBehaviourSettings(cwd, snapshot.etag, changes);
      if (outcome.kind === "saved") {
        setSnapshot(outcome.snapshot);
        setConflict(false);
        setNotice("saved");
        return true;
      }
      if (outcome.kind === "conflict") {
        setSnapshot(outcome.latest);
        setConflict(true);
        setSaveError("conflict");
        return false;
      }
      setSaveError(outcome.message);
      return false;
    } catch (reason) {
      setSaveError(reason instanceof APIError ? reason.message : messageOf(reason));
      return false;
    } finally {
      setSaving(false);
    }
  }, [cwd, saving, snapshot]);

  return {
    snapshot,
    loading,
    loadError,
    saving,
    saveError,
    notice,
    conflict,
    canEdit: canEditFrom(snapshot?.raw),
    reload: () => setRefresh((value) => value + 1),
    save,
  };
}
