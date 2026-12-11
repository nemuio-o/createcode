import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject, type TextareaHTMLAttributes } from "react";
import { useI18n } from "../../i18n";
import { FileMentionList } from "./FileMentionList";
import { PastedTextChips } from "./PastedTextChips";
import { findMention, insertMention, rankFiles, type MentionTrigger } from "./fileMentions";
import { loadProjectFiles } from "./fileMentionCache";
import {
  collapseFold,
  expandFold,
  insertFragment,
  isFoldCollapsed,
  makeFold,
  nextFoldNumber,
  pruneFolds,
  removeFold,
  resolveFolds,
  shouldFoldPaste,
  type PasteFold,
} from "./pasteFold";
import { foldsStorageKey, loadFolds, saveFolds } from "./foldStorage";

type Assist = {
  /** The list to draw above the textarea, or null. */
  listbox: ReactNode;
  /** The folded-paste chips, or null. */
  chips: ReactNode;
  /** ARIA props to spread on the textarea. */
  textareaProps: Pick<TextareaHTMLAttributes<HTMLTextAreaElement>, "aria-autocomplete" | "aria-controls" | "aria-activedescendant">;
  /** Runs first in the textarea's onKeyDown; true means the key was consumed. */
  onKeyDown: (event: KeyboardEvent<HTMLTextAreaElement>) => boolean;
  /** Re-reads the caret; call from onChange and onSelect. */
  syncCaret: () => void;
  /** Folds a long clipboard text. Returns true when it consumed the paste. */
  onPasteText: (event: { preventDefault: () => void; clipboardData: DataTransfer | null }, plainText: string) => boolean;
  /** Replaces every remaining fold token with its full text. */
  expand: (text: string) => string;
  /** The last project file list loaded for this composer (for mention sends). */
  knownFiles: string[];
};

/**
 * Wires the composer's "@" file list and long-paste folding for one draft.
 *
 * `value` is the draft (fold tokens included) and `setValue` writes it back.
 * The hook only reads the textarea for its caret; the caller keeps ownership
 * of value, sending, and disabled state.
 */
export function useComposerAssist({
  draftKey,
  value,
  setValue,
  textarea,
  cwd,
  sessionID = "",
  disabled = false,
  suppress = false,
}: {
  draftKey: string;
  value: string;
  setValue: (next: string) => void;
  textarea: RefObject<HTMLTextAreaElement | null>;
  cwd: string;
  sessionID?: string;
  disabled?: boolean;
  suppress?: boolean;
}): Assist {
  const { t } = useI18n();
  const id = useId();
  const [trigger, setTrigger] = useState<MentionTrigger | null>(null);
  const [dismissed, setDismissed] = useState("");
  const [active, setActive] = useState(0);
  const [files, setFiles] = useState<string[]>([]);
  const [loading, setLoading] = useState(false);
  const [failure, setFailure] = useState("");
  const [foldsByKey, setFoldsByKey] = useState<Record<string, PasteFold[]>>(() =>
    // Recover folds saved for this draft so an encrypted New task draft can
    // still resolve its tokens after a restart.
    draftKey ? { [draftKey]: loadFolds(foldsStorageKey(draftKey)) } : {},
  );
  const folds = foldsByKey[draftKey] || [];

  // Escape hides the list until this mention is finished (a new "@" starts one).
  const mentionKey = trigger ? String(trigger.start) : "";
  const open = !!trigger && !!cwd.trim() && !disabled && !suppress && mentionKey !== dismissed;
  const options = useMemo(
    () => (trigger && open ? rankFiles(files, trigger.query) : []),
    [files, trigger, open],
  );

  // Load the list the first time it is wanted for this workspace.
  useEffect(() => {
    if (!open || !cwd.trim()) return;
    let live = true;
    setLoading(true);
    setFailure("");
    loadProjectFiles(cwd, sessionID)
      .then((list) => { if (live) setFiles(list); })
      .catch(() => { if (live) { setFiles([]); setFailure(t("Files could not be listed. Try again.", "ファイルを取得できませんでした。もう一度お試しください。")); } })
      .finally(() => { if (live) setLoading(false); });
    return () => { live = false; };
  }, [open, cwd, sessionID]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => { setActive(0); }, [trigger?.query]);
  useEffect(() => { if (!trigger && dismissed) setDismissed(""); }, [trigger, dismissed]);

  // Load this draft's folds when the active tab or session changes.
  useEffect(() => {
    if (!draftKey) return;
    setFoldsByKey((value) =>
      value[draftKey] ? value : { ...value, [draftKey]: loadFolds(foldsStorageKey(draftKey)) },
    );
  }, [draftKey]);

  const writeFolds = (next: PasteFold[]) => {
    setFoldsByKey((value) => ({ ...value, [draftKey]: next }));
    if (draftKey) saveFolds(foldsStorageKey(draftKey), next);
  };

  // Drop chips the user edited away.
  useEffect(() => {
    const current = foldsByKey[draftKey];
    if (!current?.length) return;
    const kept = pruneFolds(value, current);
    if (kept.length !== current.length) {
      setFoldsByKey((value) => ({ ...value, [draftKey]: kept }));
      if (draftKey) saveFolds(foldsStorageKey(draftKey), kept);
    }
  }, [value, draftKey]); // eslint-disable-line react-hooks/exhaustive-deps

  const syncCaret = () => {
    const element = textarea.current;
    if (!element || element.selectionStart !== element.selectionEnd) {
      setTrigger(null);
      return;
    }
    const next = findMention(element.value, element.selectionStart ?? element.value.length);
    setTrigger((current) =>
      current && next && current.start === next.start && current.end === next.end && current.query === next.query ? current : next,
    );
  };

  const placeCaret = (position: number) => {
    requestAnimationFrame(() => {
      const element = textarea.current;
      if (!element) return;
      element.focus();
      element.setSelectionRange(position, position);
    });
  };

  const choose = (path: string) => {
    if (!trigger) return;
    const result = insertMention(value, trigger, path);
    setValue(result.value);
    setTrigger(null);
    placeCaret(result.value === value ? (textarea.current?.selectionStart ?? result.caret) : result.caret);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>): boolean => {
    if (!open || event.nativeEvent.isComposing) return false;
    if (event.key === "Escape") {
      event.preventDefault();
      setDismissed(mentionKey);
      return true;
    }
    if (!options.length) return false;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      const step = event.key === "ArrowDown" ? 1 : -1;
      setActive((index) => (index + step + options.length) % options.length);
      return true;
    }
    if ((event.key === "Enter" || event.key === "Tab") && !event.shiftKey) {
      event.preventDefault();
      choose(options[Math.min(active, options.length - 1)]);
      return true;
    }
    return false;
  };

  const onPasteText = (
    event: { preventDefault: () => void; clipboardData: DataTransfer | null },
    plainText: string,
  ): boolean => {
    if (disabled || !plainText || !shouldFoldPaste(plainText)) return false;
    event.preventDefault();
    const element = textarea.current;
    const start = element?.selectionStart ?? value.length;
    const end = element?.selectionEnd ?? start;
    const fold = makeFold(nextFoldNumber(folds), plainText);
    const result = insertFragment(value, start, end, fold.token);
    writeFolds([...folds, fold]);
    setValue(result.value);
    placeCaret(result.caret);
    return true;
  };

  const expand = (text: string) => resolveFolds(text, folds);

  const optionID = (index: number) => `${id}-mention-${index}`;
  const listID = `${id}-mention-list`;

  const listbox = open && trigger ? (
    <FileMentionList
      id={listID}
      label={t("Files", "ファイル")}
      files={options}
      activeIndex={Math.min(active, Math.max(0, options.length - 1))}
      optionID={optionID}
      loading={loading}
      failure={failure}
      query={trigger.query}
      onHover={setActive}
      onChoose={choose}
    />
  ) : null;

  const chips = folds.length ? (
    <PastedTextChips
      folds={folds}
      isCollapsed={(fold) => isFoldCollapsed(value, fold)}
      onExpand={(fold) => {
        const result = expandFold(value, fold);
        if (!result.found) return;
        setValue(result.value);
        placeCaret(result.caret);
      }}
      onCollapse={(fold) => {
        const result = collapseFold(value, fold);
        if (!result.found) return;
        setValue(result.value);
        placeCaret(result.caret);
      }}
      onRemove={(fold) => {
        const current = foldsByKey[draftKey] || [];
        const result = removeFold(value, fold);
        writeFolds(current.filter((item) => item.token !== fold.token));
        if (result.found) setValue(result.value);
      }}
    />
  ) : null;

  // A textarea may not take role="combobox" (ARIA in HTML), so it stays a textbox
  // and points at the open list with the attributes a textbox supports.
  const textareaProps: Pick<TextareaHTMLAttributes<HTMLTextAreaElement>, "aria-autocomplete" | "aria-controls" | "aria-activedescendant"> = {
    "aria-autocomplete": "list",
    ...(open ? { "aria-controls": listID } : {}),
    ...(open && options.length ? { "aria-activedescendant": optionID(Math.min(active, options.length - 1)) } : {}),
  };
  return { listbox, chips, textareaProps, onKeyDown, syncCaret, onPasteText, expand, knownFiles: files };
}
