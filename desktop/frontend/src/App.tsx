import { lazy, startTransition, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ClipboardEvent as ReactClipboardEvent, DragEvent as ReactDragEvent } from "react";
import { useI18n } from "./i18n";
import {
  Activity,
  Bot,
  Brain,
  CalendarClock,
  Check,
  ChevronLeft,
  ChevronRight,
  Circle,
  Cpu,
  Database,
  FileAudio,
  FileCode2,
  Film,
  Filter,
  Folder,
  FolderLock,
  Monitor,
  Paperclip,
  GitBranch,
  Hand,
  Home,
  Image as ImageIcon,
  Minus,
  Menu,
  MoreHorizontal,
  Palette,
  PanelRightClose,
  PanelRightOpen,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Puzzle,
  RefreshCw,
  Server,
  Sparkles,
  Square,
  Search,
  Settings,
  Target,
  Terminal,
  Unplug,
  UsersRound,
  X,
  Zap,
  ChevronDown,
} from "lucide-react";
import {
  APIError,
  isRunActive,
  connect,
  connection,
  items,
  json,
  query,
  request,
} from "./api";
import type {
  Approval,
  PendingQuestion,
  WaitingPlan,
  Change,
  Connection,
  EventRow,
  Notice,
  Project,
  Run,
  RunDetail,
  Session,
  StoredMessage,
} from "./api";
import { closeAppTab, connectPreferences, convertNewSectionTab, displayDate, groupAppTab, loadPreferences, openNewSectionTab, openProjectTab, openSearchTab, openSessionTab, reorderAppTab, returnFromSearch, savePreferences, selectTab } from "./state";
import type { SearchTarget } from "./state";
import { useBackdropPress } from "./features/app/useBackdropPress";
import { recoveryWarningText } from "./features/workspace/recoveryWords";
import { deleteNewSectionRecovery, encodeNewSectionAttachmentPaths, isSafeNewSectionAttachmentPath, listNewSectionRecovery, newSectionAttachmentPaths, newSectionOutcomeExpired, newSectionWorkspaceIdentity, saveNewSectionRecovery, submitNewSectionSafely } from "./features/workspace/newSectionRecovery";
import type { NewSectionAttachment, NewSectionDiagnostic, NewSectionDraft, NewSectionRecovery } from "./features/workspace/newSectionRecovery";
import { deleteLiveInjectionRecovery, listLiveInjectionRecovery, liveInjectionOutcomeExpired, saveLiveInjectionRecovery } from "./features/workspace/liveInjectionRecovery";
import type { LiveInjectionRecovery, LiveInjectionRecoveryEntry } from "./features/workspace/liveInjectionRecovery";
import NotificationsPopover from "./features/home/NotificationsPopover";
import AwaySummary from "./features/app/AwaySummary";
import QuickSwitcher from "./features/app/QuickSwitcherDialog";
import ZoomIndicator from "./features/app/ZoomIndicator";
import { createStreamReopener, retryTransient } from "./features/app/transientRetry";
import { NotificationSettings, useDesktopNotifications, useNotificationsPrefs } from "./features/app/Notifications";
import { applyZoom, loadZoom, saveZoom, snapZoom, ZOOM_DEFAULT, zoomIn, zoomOut } from "./features/app/zoom";
import { applyTextSize, loadTextSize, saveTextSize, snapTextSize } from "./features/app/textSize";
import SidebarSessions from "./features/home/SidebarSessions";
import SessionStatusIcon from "./features/home/SessionStatusIcon";
import { PLAN_STEPS_FOLD_HEIGHT, markRootShape, useWindowShape } from "./features/app/windowShape";
import { waitingEntries, waitingIn, waitingInAll, waitingKindsText, waitingLabel, waitingTotal } from "./features/app/waiting";
import { useOverflowStrip } from "./features/app/tabOverflow";
import { sessionStatus, sessionStatusLabel, sessionStatusTabTitle } from "./features/home/sessionStatus";
import { defaultUISettings, UISettingsConflictError } from "./features/home/homeSettingsModel";
import type { UISettings } from "./features/home/homeSettingsModel";
import { saveSettingsOnConnection } from "./features/home/settingsSave";
import { projectDisplayName } from "./features/app/projectName";
import { itemClass, MenuList, type MenuItem } from "./features/app/MenuList";
import { menuTargetOf, projectMenuItems, tabMenuItems, threadMenuItems, withTabItems, type MenuTarget } from "./features/app/objectMenu";
import { NameForm } from "./features/app/NameForm";
import { readDeepLink, registerServiceWorker, uploadToSession, withLinkedSessions, type DeepLink } from "./features/app/pwa";
import { isTemporaryWorkspace, withThreadTitles } from "./features/app/threadTitle";
import { approvalDecisionOutcome } from "./features/conversation/approvalModel";
import { watchVisualViewport } from "./features/app/viewport";
import { WebConnectionSettings } from "./features/settings/WebConnectionSettings";
import { busyRetryDelay, busySecondsLeft, classifyApiStatus, classifyConnectionFailure, draftKey, serverBusyText, temporaryStatusOf } from "./features/workspace/safety";
import { GoalPlanFields, hasGoalPlanContent } from "./features/workspace/GoalPlanFields";
import { emptyGoalPlan, goalPlanError, goalPlanRequest, normalizeGoalPlan } from "./features/workspace/goalPlan";
import type { GoalPlanDraft } from "./features/workspace/goalPlan";
import { shellInputConnectionChanging } from "./features/workspace/shellInputQueue";
import { classifyWorkspaceFailure } from "./features/workspace/workspaceFailure";
import type { WorkspaceFailure } from "./features/workspace/workspaceFailure";
import ConnectionStatus from "./features/workspace/ConnectionStatus";
import { DecisionDock } from "./features/conversation/DecisionDock";
import { CompactControl } from "./features/conversation/CompactControl";
import type { CompactResult } from "./features/conversation/CompactControl";
import { PlanStepsCard } from "./features/conversation/PlanPanel";
import { latestPlanSignal, latestPlanSteps } from "./features/conversation/planEvents";
import type { Plan, PlanDecision } from "./features/conversation/planEvents";
import VoiceInput from "./features/conversation/VoiceInput";
import SchedulePromptControl from "./features/conversation/SchedulePromptControl";
import TeamRunControl from "./features/conversation/TeamRunControl";
import TriggerControl from "./features/conversation/TriggerControl";
import { appendTaskStarterPrompt, taskStarterChoices } from "./features/conversation/TaskStarterMenu";
import type { TaskStarter } from "./features/conversation/TaskStarterMenu";
import { ComposerPlusMenu } from "./features/composer/ComposerPlusMenu";
import { ComposerModelMenu } from "./features/composer/ComposerModelMenu";
import { SendButton } from "./features/composer/SendButton";
import { ModelOverrideNote } from "./features/composer/ModelOverrideNote";
import { composerPlaceholder } from "./features/composer/composerPlaceholder";
import type { ComposerMenuGroup } from "./features/composer/ComposerPlusMenu";
import type { PDFAttachmentPreview } from "./features/conversation/pdfAttachment";
import { detailsPlacement } from "./features/details/detailsModel";
import { goalForLatestRun } from "./features/conversation/todoModel";
import { loadEventHistory, loadExactEvent, mergeSessionEvents, parseLiveEvent } from "./features/conversation/eventHistory";
import { extractTransferFiles, transferHasFiles } from "./features/conversation/composerDrop";
import { regeneratePlan } from "./features/conversation/messageActions";
import { MarksButton, useMarks } from "./features/conversation/marksPanel";
import { ContextPanelButton } from "./features/conversation/contextPanelButton";
import { quotedBlock } from "./features/conversation/sendToSession";
import { SendToSessionDialog } from "./features/conversation/sendToSessionDialog";
import { StatusStrip } from "./features/conversation/statusStripView";
import { latestActiveRun, type StatusTarget } from "./features/conversation/statusStrip";
import { resolveSessionProject, sameDirectory, sessionProjectLabel } from "./features/conversation/projectLabel";
import type { SearchHit } from "./features/search/SearchView";
import { useComposerAssist } from "./features/composer/useComposerAssist";
import { quoteBlock, insertAtCursor } from "./features/composer/quote";
import { mentionAttachmentPaths } from "./features/composer/sendMentions";
import { CommandPalette, commandQuery, filterCommands, parseCommandDraft, resolveCommand } from "./features/commands/commandPalette";
import type { CommandChoice } from "./features/commands/commandPalette";
import { ModelPicker, type ModelChoice } from "./features/models/ModelPicker";
import { ModelOptions } from "./features/models/ModelOptions";
import { plainModelID } from "./features/settings/modelSettings";
import { observeWorkspaceRuns } from "./workspaceRunRefresh";
import type { WorkspaceRunRefreshCursor } from "./workspaceRunRefresh";
import { useCloseBehavior } from "./features/settings/closeBehavior";
import { createCommandGate, isModKey, platformInfo, shortcutLabel } from "./features/app/platform";
import type { CloseMode } from "./features/settings/closeBehavior";
import { CloseBehaviorSetting } from "./features/settings/CloseBehaviorSetting";
import { QuitConfirmBanner } from "./features/settings/QuitConfirmBanner";
import { ConfirmAction } from "./features/settings/ConfirmAction";
import { connectAction, connectionStatus } from "./features/settings/connectionStatus";

const Workspace = lazy(() => import("./features/workspace/Workspace"));
const NextHome = lazy(() => import("./features/home/next/NextHome"));
import HomeProjectActions from "./features/home/HomeProjectActions";
import FirstRunGuide, { shouldShowFirstRunGuide } from "./features/home/FirstRunGuide";
import { RestrictedModeNotice, useWorkspaceRestricted } from "./features/conversation/RestrictedModeNotice";
import { SandboxFallbackNotice, SandboxSettings, sandboxFallback, useSandboxStatus } from "./features/conversation/SandboxNotice";
import RunTimeLimitSettings, { runTimeoutSeconds } from "./features/settings/RunTimeLimitSettings";

const REWIND_COMMAND: CommandChoice = { name: "rewind", description: "Restore code, conversation, or both to before an earlier request", agent: "", model: "", source: "built-in" };
import RewindPicker, { rewindPoints } from "./features/conversation/RewindPicker";
import { questionOpen, useEscapeControls } from "./features/conversation/escapeKeys";
import { useQueuedInstructions } from "./features/conversation/QueuedInstructions";
const AddProjectDialog = lazy(() => import("./features/home/AddProjectDialog"));
const HomeSettings = lazy(() => import("./features/home/HomeSettings"));
const SessionManagement = lazy(() => import("./features/settings/SessionManagement").then((module) => ({ default: module.SessionManagement })));
const StorageOverview = lazy(() => import("./features/settings/StorageOverview").then((module) => ({ default: module.StorageOverview })));
const AgentManagement = lazy(() => import("./features/settings/AgentManagement").then((module) => ({ default: module.AgentManagement })));
const NotifyWebhook = lazy(() => import("./features/settings/NotifyWebhook").then((module) => ({ default: module.NotifyWebhook })));
const Extensions = lazy(() => import("./features/settings/Extensions").then((module) => ({ default: module.Extensions })));
const ModelsOverview = lazy(() => import("./features/settings/ModelsOverview").then((module) => ({ default: module.ModelsOverview })));
const DiagnosticsPanel = lazy(() => import("./features/settings/DiagnosticsPanel").then((module) => ({ default: module.DiagnosticsPanel })));
const UpdatesPanel = lazy(() => import("./features/settings/UpdatesPanel").then((module) => ({ default: module.UpdatesPanel })));
const SearchSettings = lazy(() => import("./features/settings/SearchSettings").then((module) => ({ default: module.SearchSettings })));
const EditorSettings = lazy(() => import("./features/settings/EditorSettings").then((module) => ({ default: module.EditorSettings })));
const HandoverSettings = lazy(() => import("./features/settings/HandoverSettings").then((module) => ({ default: module.HandoverSettings })));
const MemorySettings = lazy(() => import("./features/settings/MemorySettings").then((module) => ({ default: module.MemorySettings })));
const WorkspaceTrustSettings = lazy(() => import("./features/settings/WorkspaceTrustSettings").then((module) => ({ default: module.WorkspaceTrustSettings })));
const FolderModes = lazy(() => import("./features/settings/FolderModes").then((module) => ({ default: module.FolderModes })));
const FolderAccessSettings = lazy(() => import("./features/settings/FolderAccessSettings").then((module) => ({ default: module.FolderAccessSettings })));
const DesktopControlSettings = lazy(() => import("./features/settings/DesktopControlSettings").then((module) => ({ default: module.DesktopControlSettings })));
const Conversation = lazy(() => import("./features/conversation/Conversation").then((module) => ({ default: module.Conversation })));
const DetailsPanel = lazy(() => import("./features/details/DetailsPanel"));
const TodoCard = lazy(() => import("./features/conversation/TodoCard").then((module) => ({ default: module.TodoCard })));
const GoalSummary = lazy(() => import("./features/conversation/TodoCard").then((module) => ({ default: module.GoalSummary })));
const SearchView = lazy(() => import("./features/search/SearchView").then((module) => ({ default: module.SearchView })));

const WEB_LIVE_INSTRUCTION_NOTICE = (t: (en: string, ja: string) => string) => t(
  "In the browser, new messages wait until this Run finishes. To change its direction now, stop the Run or use the desktop app.",
  "ブラウザでは、この実行が終わってから次のメッセージを送れます。今すぐ方針を変えるには、実行を停止するかデスクトップアプリを使ってください。",
);

type ComposerImageAttachment = { path: string; preview: string; inlineData?: { mediaType: string; data: string }; pendingFile?: File };
type ComposerPDFPreview = PDFAttachmentPreview & { path: string; name: string; draftBlock?: string; imagePath?: string };
type SessionModelResolution = { sessionID: string; model: string; source: string; stored: string; failed?: boolean };

function pdfDraftBlock(pdf: Pick<PDFAttachmentPreview, "pageCount" | "text" | "textTruncated"> & { name: string }) {
  return pdf.text.trim()
    ? `### Included: ${pdf.name} (PDF, ${pdf.pageCount} pages)\n${pdf.text}${pdf.textTruncated ? "\n[Text extraction stopped at the 250,000 character limit.]" : ""}`
    : undefined;
}

function removeDraftBlock(draft: string, block: string) {
  const index = draft.indexOf(block);
  if (index < 0) return { draft, removed: false };
  const before = draft.slice(0, index).replace(/\n+$/, "");
  const after = draft.slice(index + block.length).replace(/^\n+/, "");
  return { draft: before && after ? `${before}\n\n${after}` : before || after, removed: true };
}

/** Undefined when the list could not be read; an older server has no such list. */
async function readWaitingPlans(): Promise<WaitingPlan[] | undefined> {
  try {
    return await items<WaitingPlan>("/plans");
  } catch (reason) {
    return reason instanceof APIError && [404, 405, 501].includes(reason.status) ? [] : undefined;
  }
}

function approvalOrigin(server: string) {
  try {
    return new URL(server).origin;
  } catch {
    return "";
  }
}

function isImageAttachmentPath(path: string) {
  return /\.(?:png|jpe?g|webp|gif)$/i.test(path);
}

function isPDFAttachmentPath(path: string) {
  return path.toLowerCase().endsWith(".pdf");
}

function isOfficeAttachmentPath(path: string) {
  return /\.(?:docx|xlsx|pptx)$/i.test(path);
}

function isVideoAttachmentPath(path: string) {
  return /\.(?:mp4|webm)$/i.test(path);
}

function toBase64(bytes: Uint8Array) {
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000));
  return btoa(binary);
}

async function previewVideo(file: File) {
  if (file.size > 250 * 1024 * 1024) throw new Error(`${file.name}: video files are limited to 250 MiB.`);
  const url = URL.createObjectURL(file);
  const video = document.createElement("video");
  video.preload = "metadata";
  video.muted = true;
  video.playsInline = true;
  video.src = url;
  try {
    await new Promise<void>((resolve, reject) => {
      const timeout = window.setTimeout(() => reject(new Error(`${file.name}: timed out reading video metadata.`)), 10000);
      video.onloadedmetadata = () => { window.clearTimeout(timeout); resolve(); };
      video.onerror = () => { window.clearTimeout(timeout); reject(new Error(`${file.name}: this browser cannot decode the video. MP4 or WebM support depends on installed codecs.`)); };
    });
    if (!Number.isFinite(video.duration) || video.duration <= 0 || video.duration > 3600) throw new Error(`${file.name}: videos must be between 1 second and 60 minutes.`);
    const cellWidth = 640, cellHeight = 360;
    const canvas = document.createElement("canvas");
    canvas.width = cellWidth * 2;
    canvas.height = cellHeight * 2;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("Video preview canvas is unavailable.");
    context.fillStyle = getComputedStyle(document.documentElement).getPropertyValue("--cc-bg").trim() || "transparent";
    context.fillRect(0, 0, canvas.width, canvas.height);
    for (let index = 0; index < 4; index++) {
      const timestamp = video.duration * ((index + 1) / 5);
      await new Promise<void>((resolve, reject) => {
        const timeout = window.setTimeout(() => reject(new Error(`${file.name}: timed out decoding a preview frame.`)), 8000);
        video.onseeked = () => { window.clearTimeout(timeout); resolve(); };
        video.currentTime = timestamp;
      });
      if (!video.videoWidth || !video.videoHeight) throw new Error(`${file.name}: the video has no readable frame dimensions.`);
      const scale = Math.min(cellWidth / video.videoWidth, cellHeight / video.videoHeight);
      const width = Math.max(1, Math.round(video.videoWidth * scale));
      const height = Math.max(1, Math.round(video.videoHeight * scale));
      const x = (index % 2) * cellWidth + Math.floor((cellWidth - width) / 2);
      const y = Math.floor(index / 2) * cellHeight + Math.floor((cellHeight - height) / 2);
      context.drawImage(video, x, y, width, height);
      context.fillStyle = "rgba(0,0,0,.72)";
      context.fillRect((index % 2) * cellWidth + 8, Math.floor(index / 2) * cellHeight + cellHeight - 32, 100, 24);
      context.fillStyle = "white";
      const probe = document.createElement("span");
      probe.style.cssText = "position:absolute;visibility:hidden;pointer-events:none;font-size:var(--cc-type-lg);";
      document.body.appendChild(probe);
      const previewFont = parseFloat(getComputedStyle(probe).fontSize) || 14;
      probe.remove();
      context.font = `${previewFont}px sans-serif`;
      context.fillText(`${timestamp.toFixed(1)} sec`, (index % 2) * cellWidth + 14, Math.floor(index / 2) * cellHeight + cellHeight - 15);
    }
    const preview = canvas.toDataURL("image/jpeg", 0.86);
    return { preview, duration: video.duration };
  } finally {
    video.pause();
    video.removeAttribute("src");
    video.load();
    URL.revokeObjectURL(url);
  }
}

function hasMeaningfulNewSectionDraft(draft: NewSectionDraft, defaultModel: string) {
  const hasCustomModel = !!draft.model && draft.model !== defaultModel;
  return Boolean(
    draft.text.trim() ||
    draft.cwd.trim() ||
    draft.files.trim() ||
    (draft.attachments?.length || 0) > 0 ||
    draft.goal?.trim() ||
    draft.done?.trim() ||
    draft.autoContinue ||
    draft.agentName?.trim() ||
    draft.effort.trim() ||
    draft.mode !== "build" ||
    hasCustomModel,
  );
}

function workspaceRelativeAttachmentPath(filePath: string, workspacePath: string) {
  const normalize = (value: string) => value.replace(/\\/g, "/").replace(/\/{2,}/g, "/").replace(/\/$/, "");
  const file = normalize(filePath);
  const root = normalize(workspacePath);
  const relative = file.slice(root.length).replace(/^\/+/, "");
  const fileKey = file.toLocaleLowerCase();
  const rootKey = root.toLocaleLowerCase();
  if (!fileKey.startsWith(`${rootKey}/`)) return null;
  if (!relative || relative.split("/").some((part) => !part || part === "." || part === "..")) return null;
  return relative;
}

declare global {
  interface Window {
    wails?: {
      Window: { Minimise(): void; ToggleMaximise(): void; Close(): void };
      Dialogs?: {
        OpenFile(options: {
          Title?: string;
          ButtonText?: string;
          Directory?: string;
          AllowsMultipleSelection?: boolean;
          AllowsOtherFiletypes?: boolean;
          CanChooseDirectories?: boolean;
          CanChooseFiles?: boolean;
          Filters?: Array<{ DisplayName: string; Pattern: string }>;
        }): Promise<string | string[]>;
      };
      Events?: {
        On(name: string, callback: (event: { data: unknown }) => void): () => void;
        Emit(name: string, data?: unknown): unknown;
      };
    };
  }
}

const filters = [
  "In progress",
  "Needs attention",
  "Completed",
  "Notifications",
];
const activeStatus = (status: string) =>
  ["pending", "running", "queued"].includes(status);
const errorText = (error: unknown) =>
  error instanceof Error ? error.message : String(error);
type AgentChoice = { id: string; name: string; model: string; cwd: string; mode: string; system: string; created_at: number; updated_at: number };

type PromotePlan = {
  sessionID: string;
  projectPath: string;
  dryRun: boolean;
  files: string[];
  conflicts: string[];
  destinationHasGit: boolean;
};

type PromoteResult = {
  sessionID: string;
  projectPath: string;
  dryRun: boolean;
  files: string[];
  conflicts: string[];
  copied?: string[];
  overwritten?: string[];
  destinationHasGit: boolean;
  cleanupWarning?: string;
};

export default function App() {
  const { language, t } = useI18n();
  const modeHelpText = (value: string) => {
    switch (value) {
      case "ask": return t("Answers questions without changing project files.", "質問に回答します。プロジェクトのファイルは変更しません。");
      case "plan": return t("Outlines implementation steps and tests without changing project files.", "実装手順とテストを整理します。プロジェクトのファイルは変更しません。");
      case "architect": return t("Explores structure and trade-offs without changing project files.", "構成や選択肢を検討します。プロジェクトのファイルは変更しません。");
      default: return "";
    }
  };
  const [prefs, setPrefs] = useState(loadPreferences);
  const windowShape = useWindowShape();
  useEffect(() => { markRootShape(windowShape); }, [windowShape]);
  const [mobileNavigationOpen, setMobileNavigationOpen] = useState(false);

  const [railExpanded, setRailExpanded] = useState(false);

  const [workOverlayOpen, setWorkOverlayOpen] = useState(false);
  const [uiSettings, setUISettings] = useState<UISettings>(defaultUISettings);
  const [settingsETag, setSettingsETag] = useState("");
  const [conn, setConn] = useState<Connection>({
    connected: false,
    baseURL: prefs.serverURL,
  });
  const [deepLink, setDeepLink] = useState<DeepLink | null>(() => typeof window === "undefined" ? null : readDeepLink(window.location.href, window.location.origin, true));
  const approvalOriginRef = useRef(approvalOrigin(conn.baseURL));
  approvalOriginRef.current = approvalOrigin(conn.baseURL);
  const [sessions, setSessions] = useState<Session[]>([]);

  const linkedSessions = useRef<Map<string, Session>>(new Map());
  const deepLinkLookup = useRef("");
  const [projects, setProjects] = useState<Project[]>([]);
  const [projectsLoaded, setProjectsLoaded] = useState(false);
  const [associatedProject, setAssociatedProject] = useState("");
  const [sessionProjects, setSessionProjects] = useState<Record<string, string>>({});
  const [groupingError, setGroupingError] = useState(false);
  const [associationLoading, setAssociationLoading] = useState(false);
  const [associationError, setAssociationError] = useState("");
  const [associationSaving, setAssociationSaving] = useState(false);
  const [sessionOptionsOpen, setSessionOptionsOpen] = useState(false);
  const [sessionRenameOpen, setSessionRenameOpen] = useState(false);
  const [sessionRenameBusy, setSessionRenameBusy] = useState(false);
  const [sessionRenameError, setSessionRenameError] = useState("");
  const [promoteOpen, setPromoteOpen] = useState(false);
  const [promoteSessionId, setPromoteSessionId] = useState("");
  const [promoteProject, setPromoteProject] = useState("");
  const [promotePlan, setPromotePlan] = useState<PromotePlan | null>(null);
  const [promoteOverwrite, setPromoteOverwrite] = useState<string[]>([]);
  const [promoteLoading, setPromoteLoading] = useState(false);
  const [promoteBusy, setPromoteBusy] = useState(false);
  const [promoteError, setPromoteError] = useState("");
  const [promoteCopied, setPromoteCopied] = useState<string[]>([]);
  const [promoteDone, setPromoteDone] = useState<{ projectPath: string; copied: string[]; cleanupWarning?: string } | null>(null);
  const [runs, setRuns] = useState<Run[]>([]);
  const [runState, setRunState] = useState<"loading" | "ready" | "failed">("loading");
  const [resumingRunId, setResumingRunId] = useState("");
  const [retryingRunId, setRetryingRunId] = useState("");
  const [rewindPickerOpen, setRewindPickerOpen] = useState(false);
  const [injectVersion, setInjectVersion] = useState(0);
  const [resolvedModel, setResolvedModel] = useState("");
  const [resolvedModelSource, setResolvedModelSource] = useState("");
  const [modelSavingSessionID, setModelSavingSessionID] = useState("");
  const [sessionModelResolution, setSessionModelResolution] = useState<SessionModelResolution | null>(null);
  const [notices, setNotices] = useState<Notice[]>([]);
  /** The thread just put away, while Undo is offered. */
  const [putAway, setPutAway] = useState<{ session: Session; to: "trash" | "archive" } | null>(null);
  const [trashingRunning, setTrashingRunning] = useState<Session | null>(null);
  const [trashBusy, setTrashBusy] = useState(false);
  useEffect(() => {
    if (!putAway) return;
    const timer = window.setTimeout(() => setPutAway(null), 8000);
    return () => window.clearTimeout(timer);
  }, [putAway]);
  /** The menu of a thread, project or tab: where it was opened, and what gets focus back. */
  const [objectMenu, setObjectMenu] = useState<{ target: MenuTarget; at: { x: number; top: number; bottom: number }; from: HTMLElement } | null>(null);
  const [naming, setNaming] = useState<{ kind: "thread"; session: Session } | { kind: "project"; project: Project } | { kind: "tab"; tabID: string; groupID: string } | null>(null);
  const [removingProject, setRemovingProject] = useState<Project | null>(null);
  const [removingProjectBusy, setRemovingProjectBusy] = useState(false);
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [questions, setQuestions] = useState<PendingQuestion[]>([]);
  const [waitingPlans, setWaitingPlans] = useState<WaitingPlan[]>([]);
  const [approvalsState, setApprovalsState] = useState<"loading" | "ready" | "failed">("loading");
  const [questionsState, setQuestionsState] = useState<"loading" | "ready" | "failed">("loading");
  const [noticesState, setNoticesState] = useState<"loading" | "ready" | "failed">("loading");
  const [statusAt, setStatusAt] = useState<number | undefined>(undefined);
  const [messages, setMessages] = useState<StoredMessage[]>([]);
  const [messagesKey, setMessagesKey] = useState("");
  const [events, setEvents] = useState<EventRow[]>([]);
  const [eventHistoryState, setEventHistoryState] = useState<"complete" | "incomplete" | "failed">("complete");
  const [workspaceVersion, setWorkspaceVersion] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [loadedPlan, setSessionPlan] = useState<Plan | undefined>(undefined);
  const [planRetry, setPlanRetry] = useState(0);
  const [planBusy, setPlanBusy] = useState(false);
  const [planError, setPlanError] = useState("");
  const [connectionVersion, setConnectionVersion] = useState(0);
  const [stream, setStream] = useState<"connecting" | "live" | "reconnecting">(
    "connecting",
  );
  const [apiState, setApiState] = useState<
    "checking" | "online" | "partial" | "offline" | "auth-error"
  >("checking");
  const [desktopBridgeState, setDesktopBridgeState] = useState<"checking" | "available" | "unavailable">("checking");
  const [coreApiAvailable, setCoreApiAvailable] = useState(false);

  const [serverBusy, setServerBusy] = useState<{ status: number; attempt: number; retryAt: number } | null>(null);
  const [busyClock, setBusyClock] = useState(() => Date.now());
  const serverBusyActive = serverBusy !== null;

  const workspaceBusy = useRef(false);
  const revisingApproval = useRef(false);
  const refreshWorkspaceRef = useRef<(() => Promise<void>) | null>(null);
  const noteServerBusy = useCallback((status: number) => {
    setServerBusy((current) => {
      const attempt = current ? current.attempt + 1 : 0;
      return { status, attempt, retryAt: Date.now() + busyRetryDelay(attempt) };
    });
  }, []);
  const [resyncing, setResyncing] = useState(false);
  const [settings, setSettings] = useState(false);
  const [settingsCategory, setSettingsCategory] = useState("Connection");
  const [quickSwitchOpen, setQuickSwitchOpen] = useState(false);
  const { chrome, input: inputPlatform } = platformInfo();

  const [commandGate] = useState(() => createCommandGate());
  const [zoomLevel, setZoomLevel] = useState(loadZoom);
  const [textSize, setTextSize] = useState(loadTextSize);
  const [zoomNotice, setZoomNotice] = useState<number | null>(null);
  const [notificationPrefs] = useNotificationsPrefs();
  const zoomRef = useRef(zoomLevel);
  zoomRef.current = zoomLevel;
  useEffect(() => {
    applyZoom(zoomLevel);
  }, [zoomLevel]);
  useEffect(() => {
    applyTextSize(textSize);
  }, [textSize]);
  const changeTextSize = useCallback((next: number) => {
    const value = snapTextSize(next);
    setTextSize(value);
    saveTextSize(value);
  }, []);
  useEffect(() => {
    if (zoomNotice === null) return;
    const timer = window.setTimeout(() => setZoomNotice(null), 1600);
    return () => window.clearTimeout(timer);
  }, [zoomNotice]);
  const changeZoom = useCallback((next: number) => {
    const value = snapZoom(next);
    setZoomLevel(value);
    saveZoom(value);
    setZoomNotice(value);
  }, []);
  useDesktopNotifications({
    runs,
    approvals,
    questions,
    plans: waitingPlans,
    loaded: runState === "ready" && approvalsState !== "loading" && questionsState !== "loading",
    server: conn.baseURL,
    prefs: notificationPrefs,
    onOpen: (id) => openSession(id),
    titleOf: (id) => sessions.find((session) => session.id === id)?.title || t("A thread", "スレッド"),
  });
  const [canAutoReconnect, setCanAutoReconnect] = useState(false);
  const [sendTarget, setSendTarget] = useState<{ text: string } | null>(null);
  const [addProjectOpen, setAddProjectOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [newDrafts, setNewDrafts] = useState<Record<string, NewSectionDraft>>({});
  const [newSectionRecoveries, setNewSectionRecoveries] = useState<Record<string, { id: string; record: NewSectionRecovery }>>({});
  const [newSectionRecoveryConflicts, setNewSectionRecoveryConflicts] = useState<Record<string, string>>({});
  const [newSectionRecoveryState, setNewSectionRecoveryState] = useState<"checking" | "ready" | "unavailable">("checking");
  const [newSectionRecoveryError, setNewSectionRecoveryError] = useState("");
  const [liveInjectionRecoveries, setLiveInjectionRecoveries] = useState<Record<string, LiveInjectionRecoveryEntry[]>>({});
  const [liveInjectionRecoveryState, setLiveInjectionRecoveryState] = useState<"checking" | "ready" | "unavailable">("checking");
  const [liveInjectionRecoveryError, setLiveInjectionRecoveryError] = useState("");
  const [modelChoices, setModelChoices] = useState<ModelChoice[]>([]);
  const [modelPickerOpen, setModelPickerOpen] = useState(false);
  const [modelCatalogLoaded, setModelCatalogLoaded] = useState(false);
  const [providerCredentialConfigured, setProviderCredentialConfigured] = useState<boolean | null>(null);
  const [agentChoices, setAgentChoices] = useState<AgentChoice[]>([]);
  const [agentLoadError, setAgentLoadError] = useState("");
  const [commands, setCommands] = useState<CommandChoice[]>([]);
  const [commandIndex, setCommandIndex] = useState(0);
  const [commandMenuDismissed, setCommandMenuDismissed] = useState(false);
  const [searchFilters, setSearchFilters] = useState({ scope: "all", kind: "all", period: "all" });
  const [searchFilterOpen, setSearchFilterOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchScopeRequest, setSearchScopeRequest] = useState({ scope: "all" as "all" | "project" | "session", revision: 0, sessionId: undefined as string | undefined, projectPath: undefined as string | undefined });
  const [conversationTarget, setConversationTarget] = useState<{ sessionId: string; seq?: number; eventId?: number; intentId?: string; runId?: string; tool?: string; actor?: string; outcome?: string; updatedAt?: number; snippet: string; term: string } | null>(null);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [goalPlansBySession, setGoalPlansBySession] = useState<Record<string, GoalPlanDraft>>({});
  const [composerNotices, setComposerNotices] = useState<Record<string, string>>({});
  const [newSectionNotices, setNewSectionNotices] = useState<Record<string, string>>({});
  const draftsRef = useRef(drafts);
  draftsRef.current = drafts;
  const [mode, setMode] = useState("build");
  const [effort, setEffort] = useState("");
  const [sending, setSending] = useState(false);
  const [sessionGoalOpen, setSessionGoalOpen] = useState(false);
  const [newSectionGoalOpen, setNewSectionGoalOpen] = useState<Record<string, boolean>>({});
  const [scheduleCount, setScheduleCount] = useState(0);
  const [triggerCount, setTriggerCount] = useState(0);
  const [attachPaths, setAttachPaths] = useState<string[]>([]);
  const [imageAttachmentsBySession, setImageAttachmentsBySession] = useState<Record<string, ComposerImageAttachment[]>>({});
  const [pdfPreviewsBySession, setPDFPreviewsBySession] = useState<Record<string, ComposerPDFPreview[]>>({});
  const [attaching, setAttaching] = useState(false);
  const [sessionDropActive, setSessionDropActive] = useState(false);
  const [newSectionDropActive, setNewSectionDropActive] = useState(false);
  const sessionDropDepth = useRef(0);
  const newSectionDropDepth = useRef(0);
  const [decidingApproval, setDecidingApproval] = useState("");
  const [uncertainApproval, setUncertainApproval] = useState("");
  const [uncertainApprovalRecord, setUncertainApprovalRecord] = useState<Approval | null>(null);
  const [changes, setChanges] = useState<Change[]>([]);
  const [diff, setDiff] = useState("");
  const [workspaceError, setWorkspaceError] = useState<WorkspaceFailure | null>(null);
  const [workspaceLoading, setWorkspaceLoading] = useState(false);
  const [detailsFront, setDetailsFront] = useState(false);
  const activeTab = prefs.appTabs.find((tab) => tab.id === prefs.activeTabId) || prefs.appTabs[0];

  const workPaneBeside = windowShape.workPane === "beside";
  const workspaceVisible = activeTab?.kind !== "home" && (workPaneBeside ? prefs.workspace : workOverlayOpen);
  const setWorkspaceOpen = (open: boolean) => {
    if (workPaneBeside) updatePrefs({ workspace: open });
    else setWorkOverlayOpen(open);
  };
  const compactViewport = windowShape.compact;
  const sidebarOpen = compactViewport ? mobileNavigationOpen : windowShape.navigation === "rail" ? railExpanded : prefs.sidebar;
  const setSidebarOpen = (open: boolean) => {
    if (compactViewport) setMobileNavigationOpen(open);
    else if (windowShape.navigation === "rail") setRailExpanded(open);
    else updatePrefs({ sidebar: open });
  };
  const activeSearchTarget = activeTab?.kind === "search" ? activeTab.target : undefined;
  const activeSessionId = activeTab?.kind === "session" ? activeTab.sessionId : "home";
  const marks = useMarks(conn.baseURL, activeSessionId);
  const activeNewDraft = activeTab?.kind === "new" ? newDrafts[activeTab.sectionId] || { text: "", cwd: "", model: resolvedModel, mode: "build", effort: "", files: "", attachments: [], agentName: "", ...emptyGoalPlan() } : null;
  const newSectionHasImages = newSectionAttachmentPaths(activeNewDraft?.files || "").some(isImageAttachmentPath) || (activeNewDraft?.attachments || []).some((attachment) => attachment.kind === "image");
  const selectedNewSectionModel = modelChoices.find((model) => model.id === activeNewDraft?.model);
  const newSectionImageModelUnsupported = newSectionHasImages && !selectedNewSectionModel?.vision;
  const newSectionImageModelWarning = newSectionHasImages && !selectedNewSectionModel?.vision
    ? !selectedNewSectionModel
      ? t("Image support for the selected model is not confirmed. Open Settings > Models to refresh model availability or choose a model marked Vision. Your files will stay attached.", "選択中のモデルが画像に対応するか確認できません。設定 > モデルで利用状況を更新するか、画像対応と表示されたモデルを選んでください。添付ファイルは保持されます。")
      : t("The selected model is not confirmed to support image input. Choose a model marked Vision; your files will stay attached.", "選択中のモデルは画像入力に対応していると確認できません。画像対応と表示されたモデルを選んでください。添付ファイルは保持されます。")
    : "";
  const reloadConversationRef = useRef<(sessionID: string) => Promise<void>>(async () => {});
  const requestEpoch = useRef(0);
  const refreshSequence = useRef(0);
  const workspaceEpoch = useRef(0);
  const connectionEpoch = useRef(0);
  const initialDesktopBridgeProbe = useRef(false);
  const disconnectedConnectionEpoch = useRef<number | null>(null);
  const eventReconnectAttempts = useRef(0);
  const connectedRef = useRef(conn.connected);
  connectedRef.current = conn.connected;
  const submission = useRef({ signature: "", key: "" });
  const pendingLiveInjection = useRef<{ server: string; sessionID: string; runID: string; text: string; key: string; startedAt: string; recoveryId: string } | null>(null);
  const liveInjectionRecoveryServerRef = useRef("");
  const composerRef = useRef<HTMLTextAreaElement | null>(null);
  const newSectionComposerRef = useRef<HTMLTextAreaElement | null>(null);
  const attachmentFileInputRef = useRef<HTMLInputElement | null>(null);
  const newSectionFileInputRef = useRef<HTMLInputElement | null>(null);
  const videoFileInputRef = useRef<HTMLInputElement | null>(null);
  const sessionOptionsRef = useRef<HTMLDivElement | null>(null);
  const voiceRef = useRef<{ openFilePicker: () => void } | null>(null);
  const teamRef = useRef<{ open: () => void } | null>(null);
  const scheduleRef = useRef<{ open: () => void } | null>(null);
  const [schedulesFor, setSchedulesFor] = useState("");
  const triggerRef = useRef<{ open: () => void } | null>(null);
  useEffect(() => {
    setSessionOptionsOpen(false);
    setSessionRenameOpen(false);
    setSessionRenameError("");
  }, [activeSessionId]);
  useEffect(() => {
    if (sessionOptionsOpen) return;
    setSessionRenameOpen(false);
    setSessionRenameError("");
  }, [sessionOptionsOpen]);
  useEffect(() => {
    if (!promoteOpen || !promoteSessionId || !promoteProject) return;
    let alive = true;
    setPromoteLoading(true);
    setPromoteError("");
    setPromoteOverwrite([]);
    setPromoteCopied([]);
    setPromotePlan(null);
    request(`/sessions/${encodeURIComponent(promoteSessionId)}/promote`, "POST", { projectPath: promoteProject, dryRun: true })
      .then((result) => {
        if (!alive) return;
        setPromotePlan(JSON.parse(result.body) as PromotePlan);
      })
      .catch((reason) => {
        if (!alive) return;
        setPromotePlan(null);
        setPromoteError(errorText(reason));
      })
      .finally(() => {
        if (alive) setPromoteLoading(false);
      });
    return () => { alive = false; };
  }, [promoteOpen, promoteSessionId, promoteProject]);
  useEffect(() => {
    if (!sessionOptionsOpen) return;
    const dismissOnOutsidePointer = (event: PointerEvent) => {
      if (event.target instanceof Node && !sessionOptionsRef.current?.contains(event.target)) {
        setSessionOptionsOpen(false);
      }
    };
    const dismissOnEscape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      if (event.target instanceof Element && event.target.closest(".name-form-input")) return;
      setSessionOptionsOpen(false);
      sessionOptionsRef.current?.querySelector<HTMLButtonElement>(".conversation-options-trigger")?.focus();
    };
    document.addEventListener("pointerdown", dismissOnOutsidePointer);
    document.addEventListener("keydown", dismissOnEscape);
    return () => {
      document.removeEventListener("pointerdown", dismissOnOutsidePointer);
      document.removeEventListener("keydown", dismissOnEscape);
    };
  }, [sessionOptionsOpen]);
  const pendingNewSectionPrompts = useRef(new Map<string, { sessionId: string; original: string; prompt: string; mode: string; effort: string; agentName: string; key: string; safeToSend: boolean; goalPlan: GoalPlanDraft; goal: string; done: string; maxTurns: number; images: string[]; inlineImages: Array<{ id: string; name: string; data: string }>; recoveryId?: string }>());
  const [sendingNewSectionId, setSendingNewSectionId] = useState("");
  const newSectionWriteQueues = useRef(new Map<string, Promise<void>>());
  const newSectionSaveTimers = useRef(new Map<string, number>());
  const newSectionSubmitting = useRef(new Set<string>());
  const approvalInFlight = useRef(new Set<string>());
  const newSectionRecoveryIds = useRef(new Map<string, string>());
  const newSectionRecoveryRecords = useRef(new Map<string, { id: string; record: NewSectionRecovery }>());
  const recoveryServerRef = useRef("");
  const recoveredPromptStarted = useRef(new Set<string>());
  const activeSessionRef = useRef(activeSessionId);
  activeSessionRef.current = activeSessionId;
  const selected = sessions.find((session) => session.id === activeSessionId);
  const providerSetupNeeded = conn.connected && (
    providerCredentialConfigured === false || (modelCatalogLoaded && modelChoices.length === 0)
  );
  const unresolvedFirstPromptRecovery = Object.values(newSectionRecoveries).find(({ record }) => record.phase === "needs-verification" && record.firstPrompt?.sessionId === activeSessionId);
  const unresolvedLiveInjectionRecovery = selected ? liveInjectionRecoveries[selected.id] || [] : [];
  const scope = activeTab?.kind === "project" ? activeTab.path : activeTab?.kind === "session" ? sessionProjects[activeTab.sessionId] || selected?.cwd || activeTab.cwd : "";
  const cwd = selected?.cwd || scope || prefs.workspaceProject;

  const workspaceRestricted = useWorkspaceRestricted(cwd, conn.connected && activeSessionId !== "home", settings);
  const sandbox = useSandboxStatus(cwd, conn.connected && activeSessionId !== "home", settings);
  const activeDraftKey = draftKey(conn.baseURL, activeSessionId);
  const planEventData = useMemo(() => {
    const sessionEvents = events.filter((event) => event.session === activeSessionId);
    return { steps: latestPlanSteps(sessionEvents), signal: latestPlanSignal(sessionEvents) };
  }, [events, activeSessionId]);
  const draft = drafts[activeDraftKey] || "";
  const sessionGoalPlan = normalizeGoalPlan(goalPlansBySession[activeDraftKey]);
  const selectedImageAttachments = selected ? imageAttachmentsBySession[selected.id] || [] : [];
  const selectedPDFPreviews = selected ? pdfPreviewsBySession[selected.id] || [] : [];
  const imageSessionID = selected?.id || "";
  const sessionModelResolutionCurrent = !!selected && sessionModelResolution?.sessionID === selected.id;
  const sessionModelLoading = !!selected && !sessionModelResolutionCurrent;
  const sessionModelFailed = !!sessionModelResolutionCurrent && !!sessionModelResolution?.failed;
  const selectedModelID = sessionModelResolutionCurrent && sessionModelResolution?.model
    ? sessionModelResolution.model
    : selected?.model || resolvedModel;
  const sessionModelSaving = !!selected && modelSavingSessionID === selected.id;
  const sessionModelOverridden = sessionModelResolutionCurrent && (sessionModelResolution?.source === "env" || sessionModelResolution?.source === "flag");
  const newTaskModelOverridden = resolvedModelSource === "environment" || resolvedModelSource === "flag";
  const selectedAgentName = selected ? prefs.agentsBySession[`${conn.baseURL}::${selected.id}`] || "" : "";
  const selectedAgent = agentChoices.find((agent) => agent.name === selectedAgentName);
  const selectedAgentModelBlocked = sessionModelOverridden && !!selectedAgent?.model && selectedAgent.model !== selectedModelID;
  const newTaskAgent = agentChoices.find((agent) => agent.name === activeNewDraft?.agentName);
  const newTaskAgentModelBlocked = newTaskModelOverridden && !!newTaskAgent?.model && newTaskAgent.model !== resolvedModel;
  const selectedModelSupportsImages = modelChoices.some((model) => model.id === selectedModelID && (model.vision || model.visionKnown === false));
  const imageModelUnsupported = selectedImageAttachments.length > 0 && (sessionModelLoading || sessionModelFailed || !selectedModelSupportsImages);
  const modelPickerTarget = activeTab?.kind === "new" ? "new" : "session";
  const modelPickerCurrent = modelPickerTarget === "new"
    ? (newTaskModelOverridden ? resolvedModel : activeNewDraft?.model || resolvedModel)
    : selectedModelID;
  const modelDisplayName = (id: string) => modelChoices.find((model) => model.id === id)?.name || plainModelID(id);
  const effortLabel = (value: string) => value === "low" ? t("Low", "低") : value === "medium" ? t("Medium", "中") : value === "high" ? t("High", "高") : t("Auto", "自動");
  const sessionGoalOpenActive = sessionGoalOpen || hasGoalPlanContent(sessionGoalPlan);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!event.altKey || event.key.toLowerCase() !== "p") return;
      if (!conn.connected || modelChoices.length === 0) return;
      if (activeTab?.kind !== "new" && activeTab?.kind !== "session") return;
      event.preventDefault();
      setModelPickerOpen(true);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [conn.connected, modelChoices.length, activeTab?.kind]);
  useEffect(() => {
    if (!selected || !conn.connected) {
      setSessionModelResolution(null);
      return;
    }
    const sessionID = selected.id;
    let active = true;
    setSessionModelResolution(null);
    void json<Omit<SessionModelResolution, "sessionID" | "failed">>(`/sessions/${encodeURIComponent(sessionID)}/model`)
      .then((resolution) => {
        if (active) setSessionModelResolution({ ...resolution, sessionID });
      })
      .catch(() => {
        if (active) setSessionModelResolution({ sessionID, model: "", source: "", stored: selected.model, failed: true });
      });
    return () => { active = false; };
  }, [conn.connected, conn.baseURL, selected?.id]);
  useLayoutEffect(() => {
    const textarea = composerRef.current;
    if (!textarea) return;
    textarea.style.height = "auto";
    const maxHeight = 200;
    textarea.style.height = `${Math.min(Math.max(textarea.scrollHeight, 40), maxHeight)}px`;
    textarea.style.overflowY = textarea.scrollHeight > maxHeight ? "auto" : "hidden";
  }, [draft, activeDraftKey]);
  const commandMatches = commandMenuDismissed ? [] : filterCommands([REWIND_COMMAND, ...commands.filter((command) => command.name.toLowerCase() !== "rewind")], commandQuery(draft));
  const commandActiveIndex = commandMatches.length ? Math.min(commandIndex, commandMatches.length - 1) : 0;
  const commandMenuOpen = commandMatches.length > 0;
  const sessionAssist = useComposerAssist({
    draftKey: activeDraftKey,
    value: draft,
    setValue: (next) => setDrafts((value) => ({ ...value, [activeDraftKey]: next })),
    textarea: composerRef,
    cwd: selected?.cwd || "",
    sessionID: selected?.id || "",
    disabled: !selected || sending || attaching,
    suppress: commandMenuOpen,
  });
  const newSectionId = activeTab?.kind === "new" ? activeTab.sectionId : "";
  const newSectionGoalPlan = normalizeGoalPlan(activeNewDraft || undefined);
  const newSectionGoalOpenVisible = !!newSectionGoalOpen[newSectionId] || hasGoalPlanContent(newSectionGoalPlan);
  const newSectionAssist = useComposerAssist({
    draftKey: newSectionId ? `new:${newSectionId}` : "",
    value: activeNewDraft?.text || "",
    setValue: (next) => {
      if (!newSectionId) return;
      setNewDrafts((value) => ({ ...value, [newSectionId]: { ...activeNewDraft!, text: next } }));
    },
    textarea: newSectionComposerRef,
    cwd: activeNewDraft?.cwd || "",
    disabled: !activeNewDraft || sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[newSectionId],
  });
  useLayoutEffect(() => {
    const textarea = newSectionComposerRef.current;
    if (!textarea) return;
    textarea.style.height = "auto";
    const maxHeight = 200;
    textarea.style.height = `${Math.min(Math.max(textarea.scrollHeight, 40), maxHeight)}px`;
    textarea.style.overflowY = textarea.scrollHeight > maxHeight ? "auto" : "hidden";
  }, [activeNewDraft?.text, newSectionId]);
  const visibleMessages =
    messagesKey === activeDraftKey ? messages : [];
  const sessionRuns = runs.filter((run) => run.SessionID === activeSessionId);

  const latestSessionRunStatus = [...sessionRuns].sort((a, b) => b.UpdatedAt - a.UpdatedAt)[0]?.Status;

  // The plan of the thread before stays loaded until this thread's own answer comes: it is never shown or decided here.
  const sessionPlan = loadedPlan?.session_id === activeSessionId ? loadedPlan : undefined;
  const plansWaiting = useMemo(() => {
    // The open thread's own plan is read separately and sooner: the list follows it.
    const others = waitingPlans.filter((plan) => plan.session !== activeSessionId || !sessionPlan);
    return sessionPlan?.status === "awaiting_approval"
      ? [...others, { session: activeSessionId, version: sessionPlan.version, summary: sessionPlan.summary, steps: sessionPlan.steps.length, created_at: sessionPlan.created_at }] : others;
  }, [waitingPlans, sessionPlan, activeSessionId]);
  const stateSources = { runs, notices, approvals, questions, plans: plansWaiting };
  const sessionWaiting = waitingIn(activeSessionId, stateSources);
  /** Shown in the title bar while the thread list is out of sight. */
  const waitingEverywhere = waitingInAll(stateSources);
  // The number on the button is part of its name, also for a single decision.
  const waitingEverywhereLabel = t(`${waitingTotal(waitingEverywhere)} waiting for you: ${waitingKindsText(waitingEverywhere, t)}`, `判断待ち ${waitingTotal(waitingEverywhere)} 件：${waitingKindsText(waitingEverywhere, t)}`);
  const currentRun = runs
    .filter((run) => run.SessionID === activeSessionId && activeStatus(run.Status))
    .sort((a, b) => b.UpdatedAt - a.UpdatedAt)[0];
  const injectableRun = currentRun?.Status === "running" && currentRun.Kind !== "job" ? currentRun : null;
  const sendBlockedByRun = !!currentRun && !injectableRun;
  useEscapeControls({
    enabled: activeTab?.kind === "session" && !settings && !searchOpen && !(workOverlayOpen && !workPaneBeside),
    running: !!currentRun,
    onStop: () => { if (currentRun) void interruptRun(currentRun); },
    onRewind: () => setRewindPickerOpen(true),
  });
  const queuedInstructions = useQueuedInstructions(activeTab?.kind === "session" ? activeSessionId : "", injectableRun?.ID || "", injectVersion);
  const workspaceRunRefresh = useRef<WorkspaceRunRefreshCursor | undefined>(undefined);
  useEffect(() => {
    if (!conn.connected || !cwd) {
      setCommands([]);
      return;
    }
    let alive = true;
    const epoch = connectionEpoch.current;
    json<{ items: CommandChoice[] | null }>("/commands" + query({ cwd }))
      .then((value) => {
        if (alive && epoch === connectionEpoch.current) setCommands(value.items || []);
      })
      .catch(() => {
        if (alive && epoch === connectionEpoch.current) setCommands([]);
      });
    return () => { alive = false; };
  }, [conn.connected, conn.baseURL, connectionVersion, cwd]);
  const lastUserIndex = visibleMessages
    .map((message) => message.Message.role)
    .lastIndexOf("user");
  const promptAlreadyPersisted =
    lastUserIndex >= 0 &&
    visibleMessages[lastUserIndex].Message.content === currentRun?.Prompt &&
    !visibleMessages
      .slice(lastUserIndex + 1)
      .some((message) => message.Message.role === "assistant");
  const pendingPrompt =
    currentRun?.Prompt && !promptAlreadyPersisted ? currentRun.Prompt : "";
  const updatePrefs = (patch: Partial<typeof prefs>) => {

    if (patch.activeTabId !== undefined || patch.homeFilter !== undefined) setWorkOverlayOpen(false);
    setPrefs((value) => ({ ...value, ...patch }));
  };

  useEffect(() => {
    if (windowShape.navigation !== "overlay") setMobileNavigationOpen(false);
    if (windowShape.navigation !== "rail") setRailExpanded(false);
  }, [windowShape.navigation]);

  useEffect(() => {
    if (!workOverlayOpen || workPaneBeside) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (questionOpen(document) || document.querySelector('[role="dialog"][aria-modal="true"], dialog[open]')) return;
      setWorkOverlayOpen(false);
      document.querySelector<HTMLElement>(".workspace-toggle")?.focus();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [workOverlayOpen, workPaneBeside]);

  useEffect(() => {
    if (!workOverlayOpen || workPaneBeside) return;
    const frame = requestAnimationFrame(() => document.querySelector<HTMLElement>('.workspace [role="tab"][aria-selected="true"]')?.focus());
    return () => cancelAnimationFrame(frame);
  }, [workOverlayOpen, workPaneBeside]);

  const sessionIDs = sessions.map((session) => session.id).sort().join("|");
  useEffect(() => {
    setSessionProjects({});
  }, [conn.baseURL, connectionVersion]);
  useEffect(() => {
    if (!conn.connected) return;
    let alive = true;
    const ids = sessionIDs ? sessionIDs.split("|") : [];
    let cursor = 0;
    let failed = false;
    const loaded: Record<string, string> = {};
    async function load() {
      while (alive && cursor < ids.length) {
        const id = ids[cursor++];
        try {
          const value = await json<{ projectPath: string }>(`/sessions/${encodeURIComponent(id)}/workspace-association`);
          loaded[id] = value.projectPath || "";
        } catch { failed = true; }
      }
    }
    void Promise.all(Array.from({ length: Math.min(4, ids.length) }, load)).then(() => {
      if (!alive) return;
      setSessionProjects((current) => ({ ...loaded, ...current }));
      setGroupingError(failed);
    });
    return () => { alive = false; };
  }, [conn.connected, conn.baseURL, connectionVersion, sessionIDs]);

  useEffect(() => {
    if (!conn.connected || activeTab?.kind !== "session") {
      setAssociatedProject("");
      setAssociationLoading(false);
      setAssociationError("");
      return;
    }
    let alive = true;
    setAssociatedProject("");
    setAssociationLoading(true);
    setAssociationError("");
    json<{ projectPath: string }>(`/sessions/${encodeURIComponent(activeTab.sessionId)}/workspace-association`)
      .then((value) => {
        if (!alive) return;
        setAssociatedProject(value.projectPath || "");
        setSessionProjects((current) => ({ ...current, [activeTab.sessionId]: value.projectPath || "" }));
      })
      .catch((reason) => { if (alive) setAssociationError(`${t("The project of this thread could not be loaded.", "このスレッドのプロジェクトを読み込めませんでした。")} ${errorText(reason)}`); })
      .finally(() => { if (alive) setAssociationLoading(false); });
    return () => { alive = false; };
  }, [conn.connected, conn.baseURL, connectionVersion, activeTab?.id, activeTab?.kind]);

  useEffect(() => {
    savePreferences(prefs);
    const media = matchMedia("(prefers-color-scheme: dark)");
    const apply = () => {
      document.documentElement.dataset.theme =
        prefs.theme === "system"
          ? media.matches
            ? "dark"
            : "light"
          : prefs.theme;
    };
    apply();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [prefs]);
  useEffect(() => {
    if (!conn.connected) {
      setAgentChoices([]);
      setAgentLoadError("");
      return;
    }
    let alive = true;
    items<AgentChoice>("/agents").then((values) => {
      if (!alive) return;
      setAgentChoices(values);
      setAgentLoadError("");
    }).catch((reason) => {
      if (alive) setAgentLoadError(errorText(reason));
    });
    return () => { alive = false; };
  }, [conn.connected, conn.baseURL, connectionVersion]);
  async function refreshAgentChoices() {
    if (!conn.connected) return;
    try {
      setAgentChoices(await items<AgentChoice>("/agents"));
      setAgentLoadError("");
    } catch (reason) {
      setAgentLoadError(errorText(reason));
    }
  }
  const refresh = useCallback(async (): Promise<boolean> => {
    const epoch = connectionEpoch.current;
    const sequence = ++refreshSequence.current;
    let connectionFailure: Connection["errorCode"];
    setLoading(true);
    setModelCatalogLoaded(false);
    setProviderCredentialConfigured(null);
    try {
      const [s, p, status, n, a, resolved, catalog, asked, waiting] = await Promise.allSettled([
        items<Session>("/sessions?limit=200"),
        items<Project>("/projects"),
        json<{ runs: Run[] | null }>("/status"),
        items<Notice>("/notifications?limit=500"),
        items<Approval>("/approvals?status=pending", approvalOriginRef.current),
        json<{ model: string; apiKeySet?: boolean; keyNeeded?: boolean; configSources?: Record<string, string> }>("/settings"),
        json<{ items: ModelChoice[] }>("/models"),
        items<PendingQuestion>("/questions"),
        readWaitingPlans(),
      ]);
      if (
        epoch !== connectionEpoch.current ||
        sequence !== refreshSequence.current
      )
        return false;
      if (s.status === "fulfilled") setSessions(withThreadTitles(withLinkedSessions(s.value, linkedSessions.current)));
      if (p.status === "fulfilled") {
        setProjects(p.value);
        setProjectsLoaded(true);
      }
      setCoreApiAvailable(s.status === "fulfilled" || p.status === "fulfilled");
      if (status.status === "fulfilled") { setRuns(status.value.runs || []); setRunState("ready"); setStatusAt(Date.now()); }
      else setRunState("failed");
      if (n.status === "fulfilled") { setNotices(n.value); setNoticesState("ready"); }
      else setNoticesState("failed");
      if (a.status === "fulfilled") { setApprovals(a.value); setApprovalsState("ready"); }
      else setApprovalsState("failed");
      if (asked.status === "fulfilled") { setQuestions(asked.value); setQuestionsState("ready"); }
      else setQuestionsState("failed");
      if (waiting.status === "fulfilled" && waiting.value) setWaitingPlans(waiting.value);
      if (resolved.status === "fulfilled") {
        setResolvedModel(resolved.value.model);
        setResolvedModelSource(resolved.value.configSources?.model || "");
        setProviderCredentialConfigured(resolved.value.keyNeeded === false ? true : typeof resolved.value.apiKeySet === "boolean" ? resolved.value.apiKeySet : null);
      }
      if (catalog.status === "fulfilled") {
        const choices = catalog.value.items || [];
        if (resolved.status === "fulfilled" && (resolved.value.apiKeySet !== false || resolved.value.keyNeeded === false) && choices.length > 0 && resolved.value.model && !choices.some((model) => model.id === resolved.value.model)) {
          choices.push({ id: resolved.value.model, name: resolved.value.model, group: t("Configured provider", "設定済みプロバイダー"), free: false, vision: false, visionKnown: false });
        }
        setModelChoices(choices);
        setModelCatalogLoaded(true);
      }
      const results = [s, p, status, n, a, resolved];
      const homeDataRefreshed = [s, p, status, n, a].every((result) => result.status === "fulfilled");
      const reasons = results
        .filter((result) => result.status === "rejected")
        .map((result) => result.reason);
      const nextApiState = classifyApiStatus(results.map((result) => {
        if (result.status === "fulfilled") return { ok: true };
        const reason = result.reason;
        return {
          ok: false,
          status: reason instanceof APIError ? reason.status : undefined,
          reachable: reason instanceof APIError ? reason.reachable !== false : false,
        };
      }));
      setApiState(nextApiState);
      if (nextApiState === "offline") connectionFailure = "server_unavailable";
      else if (nextApiState === "auth-error") connectionFailure = "authentication_required";
      const statusOf = (reason: unknown) => reason instanceof APIError ? reason.status : undefined;
      const busyStatus = temporaryStatusOf(reasons.map(statusOf));
      if (busyStatus !== undefined) noteServerBusy(busyStatus);
      else {
        setServerBusy(null);

        if (workspaceBusy.current) {
          workspaceBusy.current = false;
          void refreshWorkspaceRef.current?.();
        }
      }

      setError([...new Set(reasons.filter((reason) => statusOf(reason) !== 429 && statusOf(reason) !== 408).map(errorText))].join(" · "));
      return homeDataRefreshed;
    } catch (e) {
      if (
        e instanceof APIError && temporaryStatusOf([e.status]) !== undefined &&
        epoch === connectionEpoch.current &&
        sequence === refreshSequence.current
      ) {
        noteServerBusy(e.status);
        return false;
      }
      if (
        epoch === connectionEpoch.current &&
        sequence === refreshSequence.current
      )
        setError(errorText(e));
      if (
        epoch === connectionEpoch.current &&
        sequence === refreshSequence.current
      )
        setCoreApiAvailable(false);
      if (
        epoch === connectionEpoch.current &&
        sequence === refreshSequence.current
      ) {
        const nextApiState =
          e instanceof APIError && [401, 403].includes(e.status)
            ? "auth-error"
            : "offline";
        setApiState(nextApiState);
        connectionFailure = nextApiState === "auth-error" ? "authentication_required" : "server_unavailable";
      }
      return false;
    } finally {
      if (
        epoch === connectionEpoch.current &&
        sequence === refreshSequence.current
      ) {
        setLoading(false);
        const errorCode = connectionFailure;
        if (errorCode && connectedRef.current && disconnectedConnectionEpoch.current !== epoch) {
          disconnectedConnectionEpoch.current = epoch;
          connectionEpoch.current++;
          setConnectionVersion((value) => value + 1);
          setConn((current) => current.connected
            ? { ...current, connected: false, errorCode }
            : current);
        }
      }
    }
  }, [noteServerBusy]);
  const refreshNotifications = useCallback(async () => {
    const epoch = connectionEpoch.current;
    try {
      const latest = await items<Notice>("/notifications?limit=500");
      if (epoch === connectionEpoch.current) { setNotices(latest); setNoticesState("ready"); }
    } catch {
      if (epoch === connectionEpoch.current) setNoticesState("failed");

    }
  }, []);
  useEffect(() => {
    if (!conn.connected) {
      setNewSectionRecoveryState("checking");
      return;
    }
    const epoch = connectionEpoch.current;
    const server = conn.recoveryScope || conn.baseURL;
    let alive = true;
    if (recoveryServerRef.current !== server) {
      recoveryServerRef.current = server;
      newSectionRecoveryIds.current.clear();
      newSectionRecoveryRecords.current.clear();
      newSectionWriteQueues.current.clear();
      recoveredPromptStarted.current.clear();
      pendingNewSectionPrompts.current.clear();
      setNewDrafts({});
      setNewSectionRecoveries({});
      setNewSectionRecoveryConflicts({});
    }
    setNewSectionRecoveryState("checking");
    setNewSectionRecoveryError("");
    void (async () => {
      try {
        const recovery = await listNewSectionRecovery(server);
        const restored = recovery.entries;
        const recovered: Array<{ id: string; workspace: string; record: NewSectionRecovery; confirmed?: boolean }> = [];
        for (let entry of restored) {
          let record = entry.record;
          if ((record.phase === "creating-session" || (record.phase === "needs-verification" && record.createRequest && !record.firstPrompt?.sessionId)) && record.createRequest) {
            if (newSectionOutcomeExpired(record.createRequest.startedAt)) {
              record = { ...record, phase: "needs-verification", warning: "Session creation status expired. It will not be repeated automatically." };
            } else {
              try {
                const status = await json<{ state: string; httpStatus?: number; id?: string; cwd?: string; requestId?: string }>(`/operations/create-session/${encodeURIComponent(record.createRequest.key)}`);
                if (status.state === "response-stored" && status.httpStatus !== undefined && status.httpStatus >= 200 && status.httpStatus < 300 && status.id) {
                  if (!status.cwd) throw new Error("The confirmed session has no workspace path.");
                  record = { ...record, workspace: status.cwd, draft: { ...record.draft, cwd: status.cwd }, phase: "session-created", firstPrompt: { ...record.firstPrompt!, sessionId: status.id, startedAt: "" }, warning: undefined };
                } else if (status.state === "not-accepted") {
                  record = { ...record, workspace: `pending:${record.sectionId}`, draft: { ...record.draft, cwd: record.projectPath || "" }, phase: "draft", createRequest: undefined, firstPrompt: undefined, diagnostics: [...(record.diagnostics || []), { stage: "create-status", outcome: "not-accepted", at: new Date().toISOString(), ...(status.requestId && /^[a-zA-Z0-9-]{1,64}$/.test(status.requestId) ? { requestId: status.requestId } : {}) } as NewSectionDiagnostic].slice(-8), warning: "The server confirmed no session was created. Review the draft and submit again." };
                } else if (status.state === "session-reserved") {
                  record = { ...record, phase: "needs-verification", diagnostics: [...(record.diagnostics || []), { stage: "create-status", outcome: "session-reserved", at: new Date().toISOString(), ...(status.requestId && /^[a-zA-Z0-9-]{1,64}$/.test(status.requestId) ? { requestId: status.requestId } : {}) } as NewSectionDiagnostic].slice(-8), warning: "A session was reserved, but its creation response is missing. Check its workspace before continuing." };
                } else if (status.state === "response-stored" && status.httpStatus !== undefined && status.httpStatus >= 400 && status.httpStatus < 500) {
                  record = { ...record, workspace: `pending:${record.sectionId}`, draft: { ...record.draft, cwd: record.projectPath || "" }, phase: "draft", createRequest: undefined, firstPrompt: undefined, warning: "The server rejected session creation. Review the fields before submitting again." };
                } else {
                  record = { ...record, phase: "needs-verification", diagnostics: [...(record.diagnostics || []), { stage: "create-status", outcome: "unknown", at: new Date().toISOString(), ...(status.httpStatus === undefined ? {} : { httpStatus: status.httpStatus }), ...(status.requestId && /^[a-zA-Z0-9-]{1,64}$/.test(status.requestId) ? { requestId: status.requestId } : {}) } as NewSectionDiagnostic].slice(-8), warning: "Session creation has no confirmed result. Automatic creation is stopped." };
                }
              } catch (error) {
                const apiError = error instanceof APIError ? error : undefined;
                record = { ...record, phase: "needs-verification", diagnostics: [...(record.diagnostics || []), { stage: "create-status", outcome: "status-unavailable", at: new Date().toISOString(), ...(apiError ? { httpStatus: apiError.status, ...(typeof apiError.payload?.title === "string" && /^[a-zA-Z0-9_.-]{1,64}$/.test(apiError.payload.title) ? { errorCode: apiError.payload.title } : {}), ...(apiError.requestId ? { requestId: apiError.requestId } : {}) } : {}) } as NewSectionDiagnostic].slice(-8), warning: "Session creation status could not be verified. Automatic creation is stopped." };
              }
            }
          } else if ((record.phase === "sending-first-prompt" || (record.phase === "needs-verification" && !!record.firstPrompt?.sessionId)) && record.firstPrompt) {
            if (newSectionOutcomeExpired(record.firstPrompt.startedAt)) {
              record = { ...record, phase: "needs-verification", warning: "First-message status expired. It will not be submitted again automatically." };
            } else {
              try {
                const status = await json<{ state: string; httpStatus?: number }>(`/operations/prompt/${encodeURIComponent(record.firstPrompt.key)}`);
                if (status.state === "response-stored" && status.httpStatus !== undefined && status.httpStatus >= 200 && status.httpStatus < 300) {
                  await deleteNewSectionRecovery(entry.id);
                  recovered.push({ ...entry, confirmed: true });
                  continue;
                }
                record = { ...record, phase: "needs-verification", warning: "The first message is not confirmed. Review the session before sending again." };
              } catch {
                record = { ...record, phase: "needs-verification", warning: "The first-message status could not be verified. Automatic sending is stopped." };
              }
            }
          }
          if (record.phase === "draft" && (record.workspace !== `pending:${record.sectionId}` || record.draft.cwd !== (record.projectPath || ""))) {
            record = { ...record, workspace: `pending:${record.sectionId}`, draft: { ...record.draft, cwd: record.projectPath || "" } };
          }
          if (record !== entry.record) {
            const saved = await saveNewSectionRecovery(server, record);
            if (saved.id !== entry.id) await deleteNewSectionRecovery(entry.id);
            entry = { ...entry, id: saved.id, record };
          }
          recovered.push(entry);
        }
        if (!alive || epoch !== connectionEpoch.current) return;
        const nextRecoveries: Record<string, { id: string; record: NewSectionRecovery }> = {};
        const nextDrafts: Record<string, NewSectionDraft> = {};
        const restoredPrompts: Array<{ pending: NonNullable<NewSectionRecovery["firstPrompt"]>; draft: NewSectionDraft; recoveryId: string; safeToSend: boolean }> = [];
        setPrefs((current) => {
          const active = current.activeTabId;
          let restoredActiveTabId = active;
          let next = current;
          for (const entry of recovered) {
            const { sectionId } = entry.record;
            // Only a folder was chosen: worth keeping for its own tab, not worth a tab where there is none.
            if (entry.record.phase === "draft" && entry.record.draft.cwd && !hasMeaningfulNewSectionDraft({ ...entry.record.draft, cwd: "" }, entry.record.draft.model) && !next.appTabs.some((tab) => tab.kind === "new" && tab.sectionId === sectionId)) continue;
            if (!entry.confirmed) {
              nextRecoveries[sectionId] = { id: entry.id, record: entry.record };
              nextDrafts[sectionId] = entry.record.draft;
            }
            next = openNewSectionTab(next, sectionId);
            if (entry.record.firstPrompt?.sessionId) {
              next = convertNewSectionTab(next, `new:${sectionId}`, entry.record.firstPrompt.sessionId, entry.record.workspace);
              if (active === `new:${sectionId}`) restoredActiveTabId = `session:${entry.record.firstPrompt.sessionId}`;
              const pending = entry.record.firstPrompt;
              if (!entry.confirmed) {
                restoredPrompts.push({ pending, draft: entry.record.draft, recoveryId: entry.id, safeToSend: entry.record.phase === "session-created" });
              }
            }
          }
          for (const conflict of recovery.conflicts) next = openNewSectionTab(next, conflict.sectionId);
          return selectTab(next, next.appTabs.some((tab) => tab.id === restoredActiveTabId) ? restoredActiveTabId : "home");
        });
        setDrafts((value) => {
          const next = { ...value };
          for (const item of restoredPrompts) {
            const plan = normalizeGoalPlan(item.draft);
            pendingNewSectionPrompts.current.set(JSON.stringify([conn.baseURL, item.pending.sessionId]), { sessionId: item.pending.sessionId, original: item.pending.originalText, prompt: item.pending.renderedPrompt, mode: item.pending.mode, effort: item.pending.effort, agentName: item.pending.agentName || "", key: item.pending.key, safeToSend: item.safeToSend, goalPlan: plan, goal: item.pending.goal || "", done: item.pending.done || "", maxTurns: item.pending.maxTurns || 1, images: item.pending.images || [], inlineImages: (item.draft.attachments || []).filter((attachment): attachment is Extract<NewSectionAttachment, { kind: "image" }> => attachment.kind === "image").map(({ id, name, data }) => ({ id, name, data })), recoveryId: item.recoveryId });
            next[draftKey(conn.baseURL, item.pending.sessionId)] = item.pending.originalText;
          }
          return next;
        });
        setGoalPlansBySession((value) => {
          const next = { ...value };
          for (const item of restoredPrompts) next[draftKey(conn.baseURL, item.pending.sessionId)] = normalizeGoalPlan(item.draft);
          return next;
        });
        for (const entry of recovered) {
          if (!entry.confirmed) {
            newSectionRecoveryIds.current.set(entry.record.sectionId, entry.id);
            newSectionRecoveryRecords.current.set(entry.record.sectionId, { id: entry.id, record: entry.record });
          }
        }
        setNewSectionRecoveries(nextRecoveries);
        setNewSectionRecoveryConflicts(Object.fromEntries(recovery.conflicts.map((conflict) => [conflict.sectionId, conflict.warning])));
        setNewDrafts(nextDrafts);
        setNewSectionRecoveryState("ready");
      } catch (reason) {
        if (!alive || epoch !== connectionEpoch.current) return;
        setNewSectionRecoveryState("unavailable");
        setNewSectionRecoveryError(`${t("The saved drafts of new threads cannot be read. Sending is disabled so that nothing is lost or sent twice.", "新しいスレッドの下書きを読み込めません。失ったり二重に送ったりしないよう、送信を止めています。")} ${errorText(reason)}`);
      }
    })();
    return () => { alive = false; };
  }, [conn.connected, conn.baseURL, conn.recoveryScope, connectionVersion]);
  useEffect(() => {
    if (!conn.connected) {
      setLiveInjectionRecoveryState("checking");
      return;
    }
    const epoch = connectionEpoch.current;
    const server = conn.recoveryScope || conn.baseURL;
    let alive = true;
    if (liveInjectionRecoveryServerRef.current !== server) {
      liveInjectionRecoveryServerRef.current = server;
      pendingLiveInjection.current = null;
      setLiveInjectionRecoveries({});
    }
    setLiveInjectionRecoveryState("checking");
    setLiveInjectionRecoveryError("");
    void listLiveInjectionRecovery(server).then((entries) => {
      if (!alive || epoch !== connectionEpoch.current) return;
      const grouped = entries.reduce<Record<string, LiveInjectionRecoveryEntry[]>>((value, entry) => {
        value[entry.record.sessionID] = [...(value[entry.record.sessionID] || []), entry];
        return value;
      }, {});
      setLiveInjectionRecoveries(grouped);
      for (const [sessionID, records] of Object.entries(grouped)) {
        if (records.length !== 1) continue;
        const entry = records[0];
        const record = entry.record;
        pendingLiveInjection.current = { server, sessionID, runID: record.runID, text: record.text, key: record.key, startedAt: record.startedAt, recoveryId: entry.id };
      }
      setLiveInjectionRecoveryState("ready");
    }).catch((reason) => {
      if (!alive || epoch !== connectionEpoch.current) return;
      setLiveInjectionRecoveryState("unavailable");

      setLiveInjectionRecoveryError(conn.web
        ? WEB_LIVE_INSTRUCTION_NOTICE(t)
        : t(`Secure live-instruction recovery is unavailable. Sending to an active Run is disabled to avoid losing or duplicating work. ${errorText(reason)}`, `指示の安全な復元を利用できません。作業の消失や重複を防ぐため、現在の実行への送信を停止しています。${errorText(reason)}`));
    });
    return () => { alive = false; };
  }, [conn.connected, conn.baseURL, conn.recoveryScope, conn.web, connectionVersion]);
  useEffect(() => {
    if (liveInjectionRecoveryState !== "ready" || activeSessionId === "home") return;
    const records = liveInjectionRecoveries[activeSessionId] || [];
    if (records.length !== 1) return;
    const key = draftKey(conn.baseURL, activeSessionId);
    if (draftsRef.current[key]?.trim()) return;
    setDrafts((value) => value[key]?.trim() ? value : { ...value, [key]: records[0].record.text });
  }, [activeSessionId, conn.baseURL, liveInjectionRecoveryState, liveInjectionRecoveries]);
  useEffect(() => {
    if (!conn.connected || newSectionRecoveryState !== "ready") return;
    const sections = prefs.appTabs.filter((tab) => tab.kind === "new");
    const timers: number[] = [];
    for (const tab of sections) {
      if (newSectionSubmitting.current.has(tab.sectionId)) continue;
      const draft = newDrafts[tab.sectionId];
      if (!draft) continue;
      const current = newSectionRecoveryRecords.current.get(tab.sectionId)?.record;
      if (current && current.phase !== "draft") continue;
      const identity = newSectionWorkspaceIdentity(draft, tab.sectionId);
      if (current && current.workspace === identity && JSON.stringify(current.draft) === JSON.stringify(draft)) continue;
      if (!hasMeaningfulNewSectionDraft(draft, resolvedModel)) continue;
      const record: NewSectionRecovery = {
        version: 1,
        sectionId: tab.sectionId,
        workspace: identity,
        ...(draft.cwd ? { projectPath: draft.cwd } : {}),
        draft,
        phase: "draft",
        createdAt: current?.createdAt || new Date().toISOString(),
      };
      const priorTimer = newSectionSaveTimers.current.get(tab.sectionId);
      if (priorTimer) window.clearTimeout(priorTimer);
      const timer = window.setTimeout(() => {
        newSectionSaveTimers.current.delete(tab.sectionId);
        if (newSectionSubmitting.current.has(tab.sectionId)) return;
        void persistNewSectionDraft(record, true).catch((reason) => {
          setNewSectionRecoveryState("unavailable");
          setNewSectionRecoveryError(`${t("The draft could not be saved. It stays open, but it cannot be sent or closed until saving works again.", "下書きを保存できませんでした。開いたままにしますが、保存できるようになるまで送信も終了もできません。")} ${errorText(reason)}`);
        });
      }, 250);
      newSectionSaveTimers.current.set(tab.sectionId, timer);
      timers.push(timer);
    }
    return () => timers.forEach((timer) => {
      window.clearTimeout(timer);
      for (const [sectionId, pending] of newSectionSaveTimers.current) {
        if (pending === timer) newSectionSaveTimers.current.delete(sectionId);
      }
    });
  }, [conn.connected, conn.baseURL, conn.recoveryScope, newSectionRecoveryState, prefs.appTabs, newDrafts, sendingNewSectionId, resolvedModel]);
  const refreshRunState = useCallback(async () => {
    const epoch = connectionEpoch.current;
    const [status, pending, asked, plans] = await Promise.allSettled([
      json<{ runs: Run[] | null }>("/status"),
      items<Approval>("/approvals?status=pending", approvalOriginRef.current),
      items<PendingQuestion>("/questions"),
      readWaitingPlans(),
    ]);
    if (epoch !== connectionEpoch.current) return;
    if (plans.status === "fulfilled" && plans.value) setWaitingPlans(plans.value);
    if (asked.status === "fulfilled") { setQuestions(asked.value); setQuestionsState("ready"); }
    else setQuestionsState("failed");
    if (status.status === "fulfilled") { setRuns(status.value.runs || []); setRunState("ready"); setStatusAt(Date.now()); }
    else setRunState("failed");
    if (pending.status === "fulfilled") { setApprovals(pending.value); setApprovalsState("ready"); }
    else setApprovalsState("failed");
  }, []);
  const probeDesktopConnection = useCallback(async (openSettingsWhenUnconfigured = false) => {
    const epoch = connectionEpoch.current;
    setDesktopBridgeState("checking");
    if (openSettingsWhenUnconfigured) setError("");
    try {
      const value = await connection();
      if (epoch !== connectionEpoch.current) return;
      setDesktopBridgeState("available");
      setCanAutoReconnect(Boolean(value.configured));
      if (value.connected) {
        connectionEpoch.current++;
        disconnectedConnectionEpoch.current = null;
        setServerBusy(null);
        setApiState("checking");
        setCoreApiAvailable(false);
        setResyncing(false);
        setStream("connecting");
        setConnectionVersion((current) => current + 1);
        setPrefs((current) => ({
          ...connectPreferences(current, value.baseURL),
        }));
        setConn(value);
      } else if (value.configured && classifyConnectionFailure(value) === "busy") {

        noteServerBusy(value.upstreamStatus!);
        setApiState("offline");
        setConn({ ...value, baseURL: prefs.serverURL, errorCode: "server_unavailable" });
      } else {
        setServerBusy(null);
        setApiState(value.errorCode === "authentication_required" ? "auth-error" : "offline");
        setConn({ ...value, baseURL: prefs.serverURL });
        if (!value.configured && openSettingsWhenUnconfigured) {
          setSettingsCategory("Connection");
          setSettings(true);
        }
      }
    } catch (e) {
      if (epoch !== connectionEpoch.current) return;
      setServerBusy(null);
      setDesktopBridgeState("unavailable");
      setCanAutoReconnect(false);
      setCoreApiAvailable(false);
      setApiState("offline");
      setConn({ connected: false, baseURL: prefs.serverURL });
      setError(errorText(e));
    }
  }, [prefs.serverURL]);
  useEffect(() => {
    if (initialDesktopBridgeProbe.current) return;
    initialDesktopBridgeProbe.current = true;
    void probeDesktopConnection();
  }, [probeDesktopConnection]);
  useEffect(() => {
    if (!conn.connected) return;
    const epoch = connectionEpoch.current;
    void refresh();
    const poll = setInterval(() => {
      if (epoch === connectionEpoch.current) void refresh();
    }, 30000);
    return () => clearInterval(poll);
  }, [conn.connected, conn.baseURL, connectionVersion, refresh]);
  useEffect(() => {

    if (conn.connected || !canAutoReconnect || conn.errorCode !== "server_unavailable" || serverBusyActive) return;
    let alive = true;
    let timer: number | undefined;
    let delay = 1000;
    const probe = async () => {
      try {
        const value = await connection();
        if (!alive) return;
        if (value.connected) {
          connectionEpoch.current++;
          disconnectedConnectionEpoch.current = null;
          setServerBusy(null);
          setApiState("checking");
          setCoreApiAvailable(false);
          setResyncing(false);
          setStream("connecting");
          setConnectionVersion((current) => current + 1);
          setPrefs((current) => connectPreferences(current, value.baseURL));
          setConn(value);
          return;
        }
        if (classifyConnectionFailure(value) === "busy") {
          noteServerBusy(value.upstreamStatus!);
          return;
        }
        if (value.errorCode === "authentication_required" || value.errorCode === "unexpected_response") {
          setCanAutoReconnect(false);
          setApiState(value.errorCode === "authentication_required" ? "auth-error" : "offline");
          setConn(value);
          return;
        }
      } catch {

      }
      if (alive) {
        timer = window.setTimeout(() => void probe(), delay);
        delay = Math.min(delay * 2, 30000);
      }
    };
    timer = window.setTimeout(() => void probe(), delay);
    return () => {
      alive = false;
      if (timer !== undefined) window.clearTimeout(timer);
    };
  }, [canAutoReconnect, conn.connected, conn.errorCode, conn.baseURL, serverBusyActive, noteServerBusy]);
  useEffect(() => {
    if (!conn.connected || stream !== "reconnecting") return;
    const epoch = connectionEpoch.current;
    let alive = true;
    const delay = Math.min(1000 * 2 ** Math.min(eventReconnectAttempts.current, 5), 30000);
    const timer = window.setTimeout(() => {
      void connection().then((value) => {
        if (!alive || epoch !== connectionEpoch.current) return;
        if (value.connected) {
          eventReconnectAttempts.current = Math.min(eventReconnectAttempts.current + 1, 5);

          return;
        }
        if (classifyConnectionFailure(value) === "busy") {

          noteServerBusy(value.upstreamStatus!);
          return;
        }
        if (value.errorCode === "authentication_required" || value.errorCode === "unexpected_response") {
          setCanAutoReconnect(false);
          setApiState(value.errorCode === "authentication_required" ? "auth-error" : "offline");
          setConn(value);
          return;
        }
        connectionEpoch.current++;
        disconnectedConnectionEpoch.current = epoch;
        setApiState("offline");
        setCoreApiAvailable(false);
        setConnectionVersion((current) => current + 1);
        setConn({ ...value, errorCode: "server_unavailable" });
      }).catch(() => {
        if (!alive || epoch !== connectionEpoch.current) return;
        connectionEpoch.current++;
        disconnectedConnectionEpoch.current = epoch;
        setApiState("offline");
        setCoreApiAvailable(false);
        setConnectionVersion((current) => current + 1);
        setConn((current) => current.connected
          ? { ...current, connected: false, errorCode: "server_unavailable" }
          : current);
      });
    }, delay);
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [conn.connected, stream]);

  const retryBusyNow = useCallback(() => {
    if (!connectedRef.current) {
      void probeDesktopConnection();
      return;
    }
    void refresh();
    if (workspaceBusy.current) {
      workspaceBusy.current = false;
      void refreshWorkspaceRef.current?.();
    }
  }, [refresh, probeDesktopConnection]);
  useEffect(() => {
    if (!serverBusy) return;
    setBusyClock(Date.now());
    const tick = window.setInterval(() => setBusyClock(Date.now()), 1000);
    const retry = window.setTimeout(retryBusyNow, Math.max(0, serverBusy.retryAt - Date.now()));
    return () => {
      window.clearInterval(tick);
      window.clearTimeout(retry);
    };
  }, [serverBusy, retryBusyNow]);
  useEffect(() => {
    if (!conn.connected) return;
    const epoch = connectionEpoch.current;
    const synchronizeAfterConnect = () => {
      if (epoch !== connectionEpoch.current) return;
      setStream("live");
      setResyncing(true);
      void Promise.all([refreshRunState(), activeSessionId === "home" ? Promise.resolve() : reloadConversationRef.current(activeSessionId)]).finally(() => {
        if (epoch === connectionEpoch.current) setResyncing(false);
      });
    };
    let stateDebounce: ReturnType<typeof setTimeout>;
    let historyDebounce: ReturnType<typeof setTimeout>;
    const synchronize = (raw: Event) => {
      if (epoch !== connectionEpoch.current) return;
      const eventType = (raw as MessageEvent).type;
      const live = activeSessionId === "home" ? undefined : parseLiveEvent(raw as MessageEvent<string>, activeSessionId);
      if (live) setEvents((current) => mergeSessionEvents(current, [live], activeSessionId));
      clearTimeout(stateDebounce);
      if (["prompt", "state", "approval", "question", "plan", "notice", "error", "cancel", "resync"].includes(eventType)) {
        stateDebounce = setTimeout(() => {
          if (epoch === connectionEpoch.current) void refreshRunState();
        }, 120);
      }
      if (eventType === "notice" || eventType === "error") void refreshNotifications();
      if (["message", "token", "tool", "log", "error", "notice", "cancel", "resync"].includes(eventType)) {
        clearTimeout(historyDebounce);
        historyDebounce = setTimeout(() => {
          if (epoch !== connectionEpoch.current) return;
          void reloadConversationRef.current(activeSessionId);
        }, 180);
      }
      if (eventType === "resync") setResyncing(true);
    };
    const nativeEvents = window.wails?.Events;
    if (nativeEvents) {
      const stopEvent = nativeEvents.On("createcode:api-event", (raw) => {
        const detail = raw.data as { id?: string; type?: string; data?: string } | undefined;
        if (!detail) return;
        synchronize(new MessageEvent(detail.type || "message", {
          data: detail.data || "",
          lastEventId: detail.id || "",
        }));
      });
      const stopState = nativeEvents.On("createcode:api-stream", (raw) => {
        const state = (raw.data as { state?: string } | undefined)?.state;
        if (state === "live") {
          eventReconnectAttempts.current = 0;
          synchronizeAfterConnect();
        }
        else if (state === "reconnecting") setStream("reconnecting");
        else setStream("connecting");
      });
      nativeEvents.Emit("createcode:events-ready");
      return () => {
        clearTimeout(stateDebounce);
        clearTimeout(historyDebounce);
        stopEvent();
        stopState();
      };
    }

    const streamTypes = ["message", "token", "tool", "state", "approval", "question", "log", "notice", "error", "prompt", "cancel", "plan", "resync"];
    let lastEventId = "";
    let hiddenAt = 0;
    const track = (raw: Event) => {
      const id = (raw as MessageEvent).lastEventId;
      if (id) lastEventId = id;
      synchronize(raw);
    };
    const open = () => {
      const params: Record<string, string> = {};
      if (activeSessionId !== "home") params.session = activeSessionId;
      if (lastEventId) params.since = lastEventId;
      const next = new EventSource(Object.keys(params).length ? `/desktop-api/events${query(params)}` : "/desktop-api/events");
      next.onopen = () => {
        eventReconnectAttempts.current = 0;
        reopener.reset();
        synchronizeAfterConnect();
      };
      next.onerror = () => {
        if (epoch !== connectionEpoch.current) return;
        if (next.readyState !== EventSource.OPEN) setStream("reconnecting");

        if (next.readyState === EventSource.CLOSED && next === source) reopener.schedule();
      };
      streamTypes.forEach((type) => next.addEventListener(type, track));
      return next;
    };
    const reopener = createStreamReopener(() => {
      if (epoch !== connectionEpoch.current || source.readyState !== EventSource.CLOSED) return;
      source = open();
    });
    let source = open();
    const onVisibility = () => {
      if (epoch !== connectionEpoch.current) return;
      if (document.visibilityState === "hidden") {
        hiddenAt = Date.now();
        return;
      }
      const away = hiddenAt ? Date.now() - hiddenAt : 0;
      hiddenAt = 0;

      if (source.readyState !== EventSource.OPEN || away > 15_000) {
        reopener.cancel();
        source.close();
        setStream("reconnecting");
        source = open();
      }
      if (away > 0 || source.readyState !== EventSource.OPEN) void refreshRunState();
    };
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("pageshow", onVisibility);
    return () => {
      clearTimeout(stateDebounce);
      clearTimeout(historyDebounce);
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("pageshow", onVisibility);
      reopener.stop();
      source.close();
    };
  }, [conn.connected, conn.baseURL, connectionVersion, activeSessionId, refreshRunState, refreshNotifications]);

  useEffect(() => watchVisualViewport(), []);

  useEffect(() => {
    if (!conn.web) return;
    void registerServiceWorker();
    const onMessage = (event: MessageEvent) => {
      const data = event.data as { type?: string; url?: string } | undefined;
      if (data?.type !== "createcode:navigate" || typeof data.url !== "string") return;
      const link = readDeepLink(data.url);
      if (link) setDeepLink(link);
    };
    const clearBadge = () => {
      if (document.visibilityState === "visible") void (navigator as Navigator & { clearAppBadge?: () => Promise<void> }).clearAppBadge?.().catch(() => undefined);
    };
    navigator.serviceWorker?.addEventListener("message", onMessage);
    document.addEventListener("visibilitychange", clearBadge);
    clearBadge();
    return () => {
      navigator.serviceWorker?.removeEventListener("message", onMessage);
      document.removeEventListener("visibilitychange", clearBadge);
    };
  }, [conn.web]);

  useEffect(() => {
    if (!deepLink || !conn.connected) return;
    const target = sessions.find((session) => session.id === deepLink.session);
    if (!target) return;
    setDeepLink(null);
    openSession(target.id, target.cwd);
  }, [deepLink, conn.connected, sessions]);

  useEffect(() => {
    let changed = false;
    for (const id of [...linkedSessions.current.keys()]) {
      if (prefs.appTabs.some((tab) => tab.kind === "session" && tab.sessionId === id)) continue;
      if (deepLink?.session === id) continue;
      linkedSessions.current.delete(id);
      changed = true;
    }
    if (changed) void refresh();
  }, [prefs.appTabs, deepLink, refresh]);

  useEffect(() => {
    if (!deepLink || !conn.connected || loading) return;
    if (sessions.some((session) => session.id === deepLink.session)) return;
    if (deepLinkLookup.current === deepLink.session) return;
    const link = deepLink;
    deepLinkLookup.current = link.session;
    void json<Session>(`/sessions/${encodeURIComponent(link.session)}`).then((found) => {
      if (!found?.id) throw new APIError("session not found", 404);
      linkedSessions.current.set(found.id, found);
      setSessions((value) => withLinkedSessions(value, linkedSessions.current));
    }).catch((reason) => {
      if (reason instanceof APIError && reason.status === 404) {
        setDeepLink((current) => current?.session === link.session ? null : current);
        setError(t("The thread for this notification is no longer available. What waits for your decision is listed on Home.", "この通知のスレッドはもうありません。判断待ちはホームに表示されています。"));
        return;
      }

      deepLinkLookup.current = "";
    });
  }, [deepLink, conn.connected, loading, sessions]);
  useEffect(() => {
    if (!conn.connected || activeSessionId === "home") {
      setSessionPlan(undefined);
      setPlanError("");
      return;
    }
    let alive = true;
    setPlanError("");
    request(`/sessions/${encodeURIComponent(activeSessionId)}/plan`)
      .then((result) => {
        if (alive) setSessionPlan(result.body ? JSON.parse(result.body) as Plan : undefined);
      })
      .catch((reason) => {
        if (!alive) return;
        if (reason instanceof APIError && reason.status === 404) { setSessionPlan(undefined); return; }
        setPlanError(errorText(reason));
      });
    return () => { alive = false; };
  }, [conn.connected, conn.baseURL, connectionVersion, activeSessionId, planEventData.signal, planRetry]);
  useEffect(() => {
    // The list says that this thread's plan waits, but its card is missing: the read failed or came too early.
    if (!sessionPlan && waitingPlans.some((plan) => plan.session === activeSessionId)) setPlanRetry((value) => value + 1);
  }, [waitingPlans]);
  useEffect(() => {
    if (!conn.connected) return;
    const timer = setInterval(() => void refreshRunState(), currentRun ? 2500 : 10000);
    return () => clearInterval(timer);
  }, [conn.connected, currentRun?.ID, refreshRunState]);
  useEffect(() => {
    if (!conn.connected) return;
    let alive = true;
    request("/ui/settings")
      .then((result) => {
        if (!alive) return;
        const value = JSON.parse(result.body) as UISettings;
        setUISettings(value);
        setSettingsETag(
          Object.entries(result.headers).find(
            ([name]) => name.toLowerCase() === "etag",
          )?.[1] || "",
        );
        setPrefs((prefs) => ({ ...prefs, restore: value.restoreTabs }));
      })
      .catch((error) => setError(errorText(error)));
    return () => {
      alive = false;
    };
  }, [conn.connected, conn.baseURL, connectionVersion]);
  async function saveUISettings(value: UISettings) {
    const startedOn = { baseURL: conn.baseURL, epoch: connectionEpoch.current };
    const result = await saveSettingsOnConnection(
      value,
      settingsETag,
      startedOn,
      () => ({ baseURL: conn.baseURL, epoch: connectionEpoch.current }),
    );
    if (result.kind === "conflict") {
      const current = JSON.parse(result.latest.body) as UISettings;
      setUISettings(current);
      setSettingsETag(Object.entries(result.latest.headers).find(([name]) => name.toLowerCase() === "etag")?.[1] || "");
      throw new UISettingsConflictError(current);
    }
    const response = result.response;
    setUISettings(JSON.parse(response.body));
    setSettingsETag(
      Object.entries(response.headers).find(
        ([name]) => name.toLowerCase() === "etag",
      )?.[1] || "",
    );
    updatePrefs({ restore: value.restoreTabs });
  }
  useEffect(() => {
    setMessages([]);
    setMessagesKey("");
    setEvents([]);
    setEventHistoryState("complete");
    setError("");
  }, [activeSessionId, conn.baseURL]);
  const reloadConversation = useCallback(async (sessionID: string) => {
    if (!conn.connected || sessionID === "home") return;
    const epoch = ++requestEpoch.current;
    try {

      const [m, history] = await retryTransient(() => Promise.all([
        items<StoredMessage>(`/sessions/${encodeURIComponent(sessionID)}/messages`),
        loadEventHistory(sessionID, async (since, limit) => json<{ items: EventRow[] | null }>(
          "/events/history" + query({ session: sessionID, since: String(since), limit: String(limit) }),
        )),
      ]), { shouldContinue: () => epoch === requestEpoch.current && activeSessionRef.current === sessionID });
      if (epoch !== requestEpoch.current || activeSessionRef.current !== sessionID) return;

      startTransition(() => {
        setMessages(m);
        setMessagesKey(draftKey(conn.baseURL, sessionID));
        setEvents((current) => mergeSessionEvents(current, history.events, sessionID));
      });
      setEventHistoryState(history.complete ? "complete" : "incomplete");
      setResyncing(false);
    } catch (e) {
      if (epoch === requestEpoch.current && activeSessionRef.current === sessionID) {
        setEventHistoryState("failed");
        setError(errorText(e));
      }
    }
  }, [conn.connected, conn.baseURL]);
  reloadConversationRef.current = reloadConversation;
  useEffect(() => {
    if (activeSessionId !== "home") void reloadConversation(activeSessionId);
  }, [activeSessionId, conn.connected, conn.baseURL, connectionVersion, reloadConversation]);
  useEffect(() => {
    workspaceEpoch.current++;
    setChanges([]);
    setDiff("");
  }, [cwd, conn.baseURL]);
  const refreshWorkspace = useCallback(async () => {
    if (!conn.connected || !cwd) return;
    setWorkspaceLoading(true);
    setWorkspaceError(null);
    const epoch = workspaceEpoch.current;
    try {
      const [c, d] = await Promise.all([
        items<Change>("/changes" + query({ cwd, sessionID: selected?.id || "" })),
        json<{ diff: string }>("/diff" + query({ cwd, sessionID: selected?.id || "" })),
      ]);
      if (epoch !== workspaceEpoch.current) return;
      setChanges(c);
      setDiff(d.diff);
    } catch (e) {

      if (e instanceof APIError && (e.status === 429 || e.status === 408)) {
        if (epoch === workspaceEpoch.current) {
          workspaceBusy.current = true;
          noteServerBusy(e.status);
        }
        return;
      }
      if (epoch === workspaceEpoch.current)
        setWorkspaceError(classifyWorkspaceFailure(e));
    } finally {
      if (epoch === workspaceEpoch.current) setWorkspaceLoading(false);
    }
  }, [conn.connected, conn.baseURL, connectionVersion, cwd, selected?.id, noteServerBusy]);
  refreshWorkspaceRef.current = refreshWorkspace;
  useEffect(() => {
    const observed = observeWorkspaceRuns(workspaceRunRefresh.current, conn.baseURL, cwd, runs);
    workspaceRunRefresh.current = observed.cursor;
    if (observed.refresh) {
      setWorkspaceVersion((value) => value + 1);
      void refreshWorkspace();
    }
  }, [runs, conn.baseURL, cwd, refreshWorkspace]);
  useEffect(() => {
    void refreshWorkspace();
  }, [refreshWorkspace]);
  useEffect(() => {
    const originTabId = activeSearchTarget?.originTabId || activeTab?.id || "home";
    const findInSession = () => {
      const sessionId = activeTab?.kind === "session" ? activeTab.sessionId : activeTab?.kind === "search" ? activeSearchTarget?.sessionId : undefined;
      const sessionCwd = activeTab?.kind === "session" ? selected?.cwd || activeTab.cwd : activeSearchTarget?.projectPath;
      startSearch(sessionId
        ? { originTabId, scope: "session", sessionId, projectPath: sessionCwd }
        : { originTabId, scope: "all", notice: "No active session. Showing all work." });
    };

    const run = (action: string) => {
      if (!commandGate(action)) return;
      switch (action) {
        case "find": findInSession(); break;
        case "find-all": startSearch({ originTabId, scope: "all" }); break;
        case "settings": setSettings(true); break;
        case "new-session": createNewSection(); break;
        case "quick-open": setQuickSwitchOpen(true); break;
        case "zoom-in": changeZoom(zoomIn(zoomRef.current)); break;
        case "zoom-out": changeZoom(zoomOut(zoomRef.current)); break;
        case "zoom-reset": changeZoom(ZOOM_DEFAULT); break;
      }
    };
    const key = (event: KeyboardEvent) => {
      if (document.querySelector("dialog[open]")) return;
      if (event.key === "Escape") {
        if (event.defaultPrevented || questionOpen(document)) return;
        if (searchOpen && activeTab?.kind === "search") { event.preventDefault(); closeSearch(); return; }
        setSettings(false);
      }

      const mod = isModKey(event, inputPlatform);
      if (mod && event.shiftKey && event.key.toLowerCase() === "f") {
        event.preventDefault(); run("find-all");
      } else if (mod && event.key.toLowerCase() === "f") {
        event.preventDefault(); run("find");
      }
      if (mod && event.key === ",") {
        event.preventDefault();
        run("settings");
      }
      if (mod && event.key === "n") {
        event.preventDefault();
        run("new-session");
      }

      if (event.isComposing || event.keyCode === 229) return;
      if (mod && !event.altKey && !event.shiftKey && event.key.toLowerCase() === "k") {
        event.preventDefault();
        run("quick-open");
      }
      if (mod && !event.altKey) {

        if (event.key === "=" || event.key === "+" || event.key === ";") {
          event.preventDefault();
          run("zoom-in");
        } else if (event.key === "-") {
          event.preventDefault();
          run("zoom-out");
        } else if (event.key === "0") {
          event.preventDefault();
          run("zoom-reset");
        }
      }
    };
    window.addEventListener("keydown", key);

    const stopMenu = window.wails?.Events?.On("createcode:menu", (raw) => {
      if (document.querySelector("dialog[open]")) return;
      const payload = Array.isArray(raw.data) ? raw.data[0] : raw.data;
      const action = (payload as { action?: unknown } | undefined)?.action;
      if (typeof action === "string") run(action);
    });
    return () => {
      window.removeEventListener("keydown", key);
      stopMenu?.();
    };
  }, [searchOpen, activeTab?.id, activeTab?.kind, activeSearchTarget, selected?.cwd, selected?.id, changeZoom, commandGate, inputPlatform]);

  function createNewSection(text = "", folder = ""): boolean {
    try {
      const sectionId = crypto.randomUUID();
      const projectPath = folder || (activeTab?.kind === "project" ? activeTab.path : "");
      setNewDrafts((value) => ({ ...value, [sectionId]: { text, cwd: projectPath, model: resolvedModel, mode: "build", effort: "", files: "", attachments: [], agentName: "", ...emptyGoalPlan() } }));
      setPrefs((value) => openNewSectionTab(value, sectionId));
      closeOverlays();
      return true;
    } catch (reason) {
      setError(errorText(reason));
      return false;
    }
  }
  async function persistNewSectionDraft(record: NewSectionRecovery, debounced = false) {
    const sectionId = record.sectionId;
    const server = conn.recoveryScope || conn.baseURL;
    const epoch = connectionEpoch.current;
    const previous = newSectionWriteQueues.current.get(sectionId) || Promise.resolve();
    let skipped = false;
    const write = previous.catch(() => {}).then(async () => {
      if (epoch !== connectionEpoch.current) throw new Error("The connection changed before this draft could be secured.");
      const current = newSectionRecoveryRecords.current.get(sectionId)?.record;
      if (debounced && current && current.phase !== "draft") {
        skipped = true;
        return;
      }
      const saved = await saveNewSectionRecovery(server, record);
      if (epoch !== connectionEpoch.current) throw new Error("The connection changed while this draft was being secured.");
      const old = newSectionRecoveryIds.current.get(sectionId);
      if (old && old !== saved.id) await deleteNewSectionRecovery(old);
      newSectionRecoveryIds.current.set(sectionId, saved.id);
      newSectionRecoveryRecords.current.set(sectionId, { id: saved.id, record });
      setNewSectionRecoveries((value) => ({ ...value, [sectionId]: { id: saved.id, record } }));
    });
    newSectionWriteQueues.current.set(sectionId, write);
    await write;
    return skipped ? newSectionRecoveryRecords.current.get(sectionId)?.record || record : record;
  }
  function startSearch(target: SearchTarget, queryText = "") {
    setSearchOpen(true);
    setSearch(queryText);
    setSearchScopeRequest((value) => ({ scope: target.scope, revision: value.revision + 1, sessionId: target.sessionId, projectPath: target.projectPath }));
    setPrefs((value) => openSearchTab(value, target));
    closeOverlays();
  }
  function closeSearch() {
    setSearchOpen(false);
    setPrefs((value) => returnFromSearch(value));
  }
  function openSearch(queryText = "") {
    const originTabId = activeSearchTarget?.originTabId || activeTab?.id || "home";
    const originTab = prefs.appTabs.find((tab) => tab.id === originTabId);
    const selectedSessionId = activeTab?.kind === "session" ? activeTab.sessionId : activeSearchTarget?.sessionId;
    const selectedProject = activeTab?.kind === "project" ? activeTab.path : activeTab?.kind === "session" ? selected?.cwd || activeTab.cwd : activeSearchTarget?.projectPath || (originTab?.kind === "project" ? originTab.path : originTab?.kind === "session" ? originTab.cwd : prefs.workspaceProject);
    const target: SearchTarget = searchFilters.scope === "session" && selectedSessionId
      ? { originTabId, scope: "session", sessionId: selectedSessionId, projectPath: selectedProject }
      : searchFilters.scope === "project" && selectedProject
        ? { originTabId, scope: "project", projectPath: selectedProject }
        : { originTabId, scope: "all", ...(searchFilters.scope !== "all" ? { notice: "The selected search scope is unavailable here. Showing all work." } : {}) };
    startSearch(target, queryText);

    setSearchFilterOpen(false);
  }
  async function sendNewSection() {
    if (!activeNewDraft || !activeTab || activeTab.kind !== "new" || !activeNewDraft.text.trim() || sending || !conn.connected) return;
    const goalPlan = normalizeGoalPlan(activeNewDraft);
    const goalError = goalPlanError(goalPlan);
    if (goalError) {
      setError(goalError === "goal-required" ? t("Enter a goal before enabling automatic continuation.", "自動続行するには目標を入力してください。") : goalError === "completion-required" ? t("Enter a completion check command before enabling automatic continuation.", "自動続行するには完了判定コマンドを入力してください。") : t("Choose between 2 and 100 turns.", "ターン数は2〜100で指定してください。"));
      return;
    }
    const goalRequest = goalPlanRequest(goalPlan);
    if (newSectionRecoveryConflicts[activeTab.sectionId]) { setError(recoveryWarningText(newSectionRecoveryConflicts[activeTab.sectionId], t)); return; }
    const attachmentPaths = newSectionAttachmentPaths(activeNewDraft.files);
    if (attachmentPaths.length && !activeNewDraft.cwd.trim()) { setError(t("File attachments need a project workspace. Choose a project, then add files from that folder.", "ファイル添付にはプロジェクト作業フォルダが必要です。プロジェクトを選び、そのフォルダ内のファイルを追加してください。")); return; }
    if (attachmentPaths.some((path) => !isSafeNewSectionAttachmentPath(path))) { setError(t("A saved file reference is outside the project folder. Remove it and attach the file again from the project.", "保存されたファイル参照がプロジェクトフォルダ外です。削除して、プロジェクト内から添付し直してください。")); return; }
    if (newSectionImageModelUnsupported) { setError(t("The selected model cannot read images. Choose a model marked Vision; your files will stay attached.", "選択中のモデルは画像を読めません。Vision対応モデルを選んでください。ファイルは添付したまま保持されます。")); return; }
    if (newSectionRecoveryState !== "ready") { setError(newSectionRecoveryError || t("Drafts cannot be saved safely right now, so sending is disabled.", "下書きを安全に保存できないため、送信できません。")); return; }
    const sectionId = activeTab.sectionId, projectPath = activeNewDraft.cwd.trim(), original = { ...activeNewDraft, ...goalPlan, cwd: "" };
    const existing = newSectionRecoveryRecords.current.get(sectionId)?.record;
    if (existing && existing.phase !== "draft") {
      setError(existing.warning ? recoveryWarningText(existing.warning, t) : t("An earlier attempt of this thread has no confirmed result. It is not sent again automatically.", "このスレッドには結果を確認できていない操作があります。自動では再送しません。"));
      return;
    }
    const record: NewSectionRecovery = {
      ...existing,
      version: 1,
      sectionId,
      workspace: newSectionWorkspaceIdentity(original, sectionId),
      ...(projectPath ? { projectPath } : {}),
      draft: original,
      phase: "draft",
      createdAt: existing?.createdAt || new Date().toISOString(),
    };
    const timer = newSectionSaveTimers.current.get(sectionId);
    if (timer) window.clearTimeout(timer);
    newSectionSaveTimers.current.delete(sectionId);
    newSectionSubmitting.current.add(sectionId);
    setSending(true); setSendingNewSectionId(`new:${sectionId}`); setError("");
    try {
      const result = await submitNewSectionSafely(record, {
        render: async (draft) => {
          const paths = newSectionAttachmentPaths(draft.files);
          const uploadedAttachments = draft.attachments || [];
          const uploadedText = uploadedAttachments.flatMap((attachment) => attachment.kind === "text"
            ? [`### Included: ${attachment.name}\n${attachment.text}`]
            : attachment.kind === "image" && attachment.promptText ? [attachment.promptText] : []).join("\n\n");
          const officeFiles = uploadedAttachments.filter((attachment): attachment is Extract<NewSectionAttachment, { kind: "office" }> => attachment.kind === "office").map(({ name, data }) => ({ name, data }));

          const prompt = [newSectionAssist.expand(draft.text), uploadedText].filter((part) => part.trim()).join("\n\n");

          const mentioned = mentionAttachmentPaths(prompt, newSectionAssist.knownFiles);
          const textPaths = [...new Set([
            ...paths.filter((path) => !isImageAttachmentPath(path) && !isPDFAttachmentPath(path) && !isOfficeAttachmentPath(path)),
            ...mentioned,
          ])];
          if (!paths.length && !officeFiles.length && !mentioned.length) return prompt;
          if (paths.some(isVideoAttachmentPath)) throw new Error(t("For a first message, choose a video from your device with Add files or images so CreateCode can prepare a local preview.", "最初のメッセージでは、CreateCodeがローカルでプレビューを作れるよう「ファイル・画像を追加」から端末の動画を選択してください。"));
          const images = paths.filter(isImageAttachmentPath);
          const pdfs = paths.filter(isPDFAttachmentPath);
          const offices = paths.filter(isOfficeAttachmentPath);
          const result = await json<{ rendered: string }>("/attachments/render", "POST", { cwd: projectPath, paths: textPaths, images, pdfs, offices, officeFiles, prompt, includeImagePreviews: false });
          return result.rendered || prompt;
        },
        createSession: (body, key) => json<{ id: string; cwd: string }>("/sessions", "POST", body, { "Idempotency-Key": key }),
        sendPrompt: async (prompt, key) => { await json("/prompt", "POST", { sessionID: prompt.sessionId, cwd: prompt.cwd, prompt: prompt.prompt, images: prompt.images || [], inlineImages: prompt.inlineImages || [], mode: prompt.mode, effort: prompt.effort, agentName: prompt.agentName || "", goal: prompt.goal || "", done: prompt.done || "", maxTurns: prompt.maxTurns || 1, timeoutSeconds: runTimeoutSeconds(loadPreferences().runTimeoutMinutes), async: true }, { "Idempotency-Key": key }); },
        status: (operation, key) => json(`/operations/${operation}/${encodeURIComponent(key)}`),
        persist: persistNewSectionDraft,
        remove: async () => {
          const id = newSectionRecoveryIds.current.get(sectionId);
          if (id) await deleteNewSectionRecovery(id);
          newSectionRecoveryIds.current.delete(sectionId);
          newSectionRecoveryRecords.current.delete(sectionId);
          setNewSectionRecoveries((value) => { const next = { ...value }; delete next[sectionId]; return next; });
        },
        newKey: () => crypto.randomUUID(),
        now: () => new Date().toISOString(),
      });
      const saved = result.record;
      if (result.sessionId) {
        const sessionKey = draftKey(conn.baseURL, result.sessionId);
        setGoalPlansBySession((value) => ({ ...value, [sessionKey]: goalPlan }));
        setPrefs((value) => {
          const converted = convertNewSectionTab(value, `new:${sectionId}`, result.sessionId!, saved.workspace);
          if (!original.agentName) return converted;
          return { ...converted, agentsBySession: { ...converted.agentsBySession, [`${conn.baseURL}::${result.sessionId}`]: original.agentName } };
        });
        setDrafts((value) => ({ ...value, [draftKey(conn.baseURL, result.sessionId!)]: result.state === "submitted" ? "" : original.text }));
        setMode(original.mode); setEffort(original.effort);
        if (result.state !== "submitted" && saved.firstPrompt) {
          const key = JSON.stringify([conn.baseURL, result.sessionId]);
          pendingNewSectionPrompts.current.set(key, { sessionId: result.sessionId, original: saved.firstPrompt.originalText, prompt: saved.firstPrompt.renderedPrompt, mode: saved.firstPrompt.mode, effort: saved.firstPrompt.effort, agentName: saved.firstPrompt.agentName || "", key: saved.firstPrompt.key, safeToSend: false, goalPlan, goal: saved.firstPrompt.goal || goalRequest.goal, done: saved.firstPrompt.done || goalRequest.done, maxTurns: saved.firstPrompt.maxTurns || goalRequest.maxTurns, images: saved.firstPrompt.images || [], inlineImages: (saved.draft.attachments || []).filter((attachment): attachment is Extract<NewSectionAttachment, { kind: "image" }> => attachment.kind === "image").map(({ id, name, data }) => ({ id, name, data })), recoveryId: newSectionRecoveryIds.current.get(sectionId) });
        }
      }
      if (result.state === "submitted") {
        setNewDrafts((value) => { const next = { ...value }; delete next[sectionId]; return next; });
        if (result.sessionId) { await refresh(); await reloadConversation(result.sessionId); }
      } else {
        newSectionRecoveryRecords.current.set(sectionId, { id: newSectionRecoveryIds.current.get(sectionId) || "", record: saved });
        setNewSectionRecoveries((value) => ({ ...value, [sectionId]: { id: newSectionRecoveryIds.current.get(sectionId) || "", record: saved } }));
        setError(saved.warning ? recoveryWarningText(saved.warning, t) : t("The result could not be confirmed. It is not sent again automatically.", "結果を確認できませんでした。自動では再送しません。"));
      }
    } catch (reason) {
      const saved = newSectionRecoveryRecords.current.get(sectionId)?.record;
      if (saved?.phase === "draft") setError(errorText(reason));
      else setError(`${t("The new thread could not be sent. Its draft is kept; check the server before you send it again.", "新しいスレッドを送信できませんでした。下書きは残っています。再送する前にサーバーの状態を確認してください。")} ${errorText(reason)}`);
    }
    finally { newSectionSubmitting.current.delete(sectionId); setSending(false); setSendingNewSectionId(""); }
  }
  /** Settings changed which providers are connected, or loaded a provider's models. */
  async function reloadModels() {
    const epoch = connectionEpoch.current;
    try {
      const [catalog, current] = await Promise.all([json<{ items: ModelChoice[] }>("/models"), json<{ model: string; apiKeySet?: boolean; keyNeeded?: boolean }>("/settings")]);
      if (epoch !== connectionEpoch.current) return;
      setModelChoices(catalog.items || []);
      setResolvedModel(current.model);
      setProviderCredentialConfigured(current.keyNeeded === false || (current.apiKeySet ?? null));
    } catch { /* The lists on screen stay; the settings screen reports its own failures. */ }
  }
  async function changeSessionModel(model: string): Promise<boolean> {
    if (!selected || !model || modelSavingSessionID === selected.id || sessionModelOverridden) return false;
    if (model === selectedModelID) return true;
    const sessionID = selected.id, epoch = connectionEpoch.current;
    setModelSavingSessionID(sessionID);
    try {
      const resolution = await json<Omit<SessionModelResolution, "sessionID" | "failed">>(`/sessions/${encodeURIComponent(sessionID)}/model`, "PUT", { model });
      if (epoch !== connectionEpoch.current || activeSessionRef.current !== sessionID) return false;
      setSessionModelResolution({ ...resolution, sessionID });
      setSessions((value) => value.map((item) => item.id === sessionID ? { ...item, model: resolution.stored } : item));
      return true;
    } catch (reason) { setError(t(`Model could not be updated. ${errorText(reason)}`, `モデルを変更できませんでした。${errorText(reason)}`)); return false; }
    finally { setModelSavingSessionID((current) => current === sessionID ? "" : current); }
    return false;
  }
  function changeNewSectionAgent(name: string) {
    if (!activeTab || activeTab.kind !== "new" || !activeNewDraft) return;
    const agent = agentChoices.find((item) => item.name === name);
    const agentModel = newTaskModelOverridden ? resolvedModel : agent?.model || activeNewDraft.model;
    setNewDrafts((value) => ({
      ...value,
      [activeTab.sectionId]: {
        ...activeNewDraft,
        agentName: name,
        ...(agent ? { model: agentModel, mode: agent.mode || activeNewDraft.mode } : {}),
      },
    }));
  }
  async function changeSessionAgent(name: string) {
    if (!selected) return;
    const agent = agentChoices.find((item) => item.name === name);
    if (agent?.model && !sessionModelOverridden && !(await changeSessionModel(agent.model))) return;
    const key = `${conn.baseURL}::${selected.id}`;
    setPrefs((value) => {
      const agentsBySession = { ...value.agentsBySession };
      if (name) agentsBySession[key] = name;
      else delete agentsBySession[key];
      return { ...value, agentsBySession };
    });
    if (!agent) return;
    setMode(agent.mode || "plan");
  }
  function openSession(id: string, sessionCwd?: string) {
    const targetCwd =
      sessionCwd || sessions.find((session) => session.id === id)?.cwd || "";
    closeOverlays();
    setPrefs((value) => openSessionTab(value, id, targetCwd));
  }
  function openSchedules(id: string) {
    openSession(id);
    setSchedulesFor(id);
  }
  useEffect(() => {
    // The composer that holds the dialog may appear some renders after the thread was opened.
    if (!schedulesFor) return;
    if (activeSessionId !== schedulesFor) { setSchedulesFor(""); return; }
    if (!selected || !scheduleRef.current) return;
    scheduleRef.current.open();
    setSchedulesFor("");
  });
  function openPromote(session: Session) {
    setSessionOptionsOpen(false);
    setPromoteSessionId(session.id);
    const linked = sessionProjects[session.id] || (session.id === activeSessionId ? associatedProject : "");
    setPromoteProject(projects.some((project) => project.path === linked) ? linked : projects[0]?.path || "");
    setPromotePlan(null);
    setPromoteOverwrite([]);
    setPromoteError("");
    setPromoteCopied([]);
    setPromoteDone(null);
    setPromoteOpen(true);
  }
  async function confirmPromote() {
    if (!promoteSessionId || !promoteProject || promoteBusy) return;
    const missing = (promotePlan?.conflicts || []).filter((file) => !promoteOverwrite.includes(file));
    if (missing.length) {
      setPromoteError(t("Choose overwrite for every file that already exists in the project.", "プロジェクトにすでにあるファイルはすべて上書きを選んでください。"));
      return;
    }
    setPromoteBusy(true);
    setPromoteError("");
    setPromoteCopied([]);
    try {
      const response = await request(`/sessions/${encodeURIComponent(promoteSessionId)}/promote`, "POST", { projectPath: promoteProject, dryRun: false, overwrite: promoteOverwrite });
      const result = JSON.parse(response.body) as PromoteResult;
      setPromoteDone({ projectPath: result.projectPath, copied: result.copied || [], cleanupWarning: result.cleanupWarning });
      setSessions((value) => value.map((item) => item.id === promoteSessionId ? { ...item, cwd: result.projectPath } : item));
      setSessionProjects((current) => { const next = { ...current }; delete next[promoteSessionId]; return next; });
      if (activeSessionRef.current === promoteSessionId) setAssociatedProject("");
      void refresh();
    } catch (reason) {
      if (reason instanceof APIError) {
        const copied = Array.isArray(reason.payload?.copied) ? reason.payload?.copied as string[] : [];
        setPromoteCopied(copied);
        if (reason.status === 409) {
          try {
            const retry = await request(`/sessions/${encodeURIComponent(promoteSessionId)}/promote`, "POST", { projectPath: promoteProject, dryRun: true });
            setPromotePlan(JSON.parse(retry.body) as PromotePlan);
            setPromoteOverwrite([]);
          } catch {
            setPromotePlan(null);
          }
        }
      }
      setPromoteError(errorText(reason));
    } finally {
      setPromoteBusy(false);
    }
  }
  async function renameSession(session: Session, title: string): Promise<boolean> {
    if (sessionRenameBusy) return false;
    if (!title) {
      setSessionRenameError(t("Enter a thread name.", "スレッド名を入力してください。"));
      return false;
    }
    setSessionRenameBusy(true);
    setSessionRenameError("");
    try {
      const current = await request(`/sessions/${encodeURIComponent(session.id)}`);
      const etag = current.headers.ETag || current.headers.etag || "";
      if (!etag || etag === "*") throw new APIError("The server did not provide a safe session version. Refresh and try again.", 428);
      const result = await request(`/sessions/${encodeURIComponent(session.id)}`, "PATCH", { title }, { "If-Match": etag });
      const updated = JSON.parse(result.body) as Session;
      setSessions((value) => withThreadTitles(value.map((item) => item.id === updated.id ? { ...item, ...updated } : item)));
      setSessionRenameOpen(false);
      return true;
    } catch (reason) {
      if (reason instanceof APIError && reason.status === 412) {
        setSessionRenameError(t("This thread was changed elsewhere. Reloading the latest name.", "別の場所でスレッドが変更されました。最新の名前を読み込みます。"));
        setSessionRenameOpen(false);
        await refresh();
      } else {
        setSessionRenameError(reason instanceof Error ? reason.message : String(reason));
      }
      return false;
    } finally {
      setSessionRenameBusy(false);
    }
  }
  async function setArchived(session: Session, archived: boolean) {
    try {
      const current = await request(`/sessions/${encodeURIComponent(session.id)}`);
      const etag = current.headers.ETag || current.headers.etag || "";
      if (!etag || etag === "*") throw new APIError("The server did not provide a safe session version. Refresh and try again.", 428);
      await request(`/sessions/${encodeURIComponent(session.id)}`, "PATCH", { archived }, { "If-Match": etag });
    } catch (reason) {
      setError(errorText(reason));
      return;
    }
    if (archived) {
      setSessions((value) => value.filter((item) => item.id !== session.id));
      closeSessionTab(session.id);
      setPutAway({ session, to: "archive" });
    }
    await refresh();
  }
  function closeSessionTab(sessionID: string) {
    const open = prefs.appTabs.find((tab) => tab.kind === "session" && tab.sessionId === sessionID);
    if (open) void closeTab(open.id);
  }
  async function togglePinned(session: Session) {
    const pinned = !session.pinned;
    setSessions((value) => value.map((item) => item.id === session.id ? { ...item, pinned } : item));
    try {
      const current = await request(`/sessions/${encodeURIComponent(session.id)}`);
      const result = await request(`/sessions/${encodeURIComponent(session.id)}`, "PATCH", { pinned }, { "If-Match": current.headers.ETag || current.headers.etag || "" });
      const updated = JSON.parse(result.body) as Session;
      setSessions((value) => withThreadTitles(value.map((item) => item.id === updated.id ? updated : item)));
    } catch (reason) {
      setSessions((value) => value.map((item) => item.id === session.id ? { ...item, pinned: session.pinned } : item));
      setError(errorText(reason));
    }
  }
  async function trashSession(session: Session, stopRunning = false) {
    if (!stopRunning && runs.some((run) => run.SessionID === session.id && activeStatus(run.Status))) {
      setTrashingRunning(session);
      return;
    }
    setTrashBusy(true);
    try {
      await request(`/sessions/${encodeURIComponent(session.id)}/trash${stopRunning ? "?stopRunning=true" : ""}`, "POST");
    } catch (reason) {
      if (!stopRunning && isRunActive(reason)) setTrashingRunning(session);
      else setError(isRunActive(reason) ? t("The run did not stop, so the thread was not moved to the trash. Try again in a moment.", "実行が止まらなかったため、ゴミ箱へ移していません。少し待ってからもう一度試してください。") : errorText(reason));
      return;
    } finally {
      setTrashBusy(false);
    }
    setTrashingRunning(null);
    setSessions((value) => value.filter((item) => item.id !== session.id));
    closeSessionTab(session.id);
    setPutAway({ session, to: "trash" });
    void refresh();
  }
  async function undoPutAway({ session, to }: { session: Session; to: "trash" | "archive" }) {
    setPutAway(null);
    if (to === "archive") { await setArchived(session, false); return; }
    try { await request(`/trash/${encodeURIComponent(session.id)}/restore`, "POST"); }
    catch (reason) { setError(errorText(reason)); }
    await refresh();
  }
  function openProject(path: string): boolean {
    if (!path.trim()) return false;
    try {
      closeOverlays();
      setPrefs((value) => openProjectTab(value, path));
      return true;
    } catch (reason) {
      setError(errorText(reason));
      return false;
    }
  }
  async function addProject(path: string, name: string) {
    if (!conn.connected) throw new APIError("Connect to a CreateCode server before adding a project.", 503, undefined, false);
    const epoch = connectionEpoch.current;
    await json<{ items: unknown[] }>("/fs/tree" + query({ cwd: path, path: ".", limit: "1" }));
    if (epoch !== connectionEpoch.current) throw new APIError("The server connection changed while checking this folder. Check the project list before retrying.", 409);
    const result = await json<{ path: string }>("/projects", "POST", { path, name });
    if (epoch !== connectionEpoch.current) throw new APIError("The folder may have been registered on the previous server. Check the current project list before retrying.", 409);
    await refresh();
    if (epoch !== connectionEpoch.current) throw new APIError("The server connection changed after the folder was registered. Check the current project list before retrying.", 409);
    openProject(result?.path || path);
  }
  function orderProjects(list: Project[]) {
    return [...list].sort((left, right) => Number(!!right.favorite) - Number(!!left.favorite)
      || (right.last_used || 0) - (left.last_used || 0)
      || left.name.localeCompare(right.name));
  }
  async function setProjectFavorite(path: string, favorite: boolean) {
    if (!conn.connected) throw new APIError("Connect to a CreateCode server before changing project favorites.", 503, undefined, false);
    const epoch = connectionEpoch.current;
    await json<void>("/projects/favorite", "POST", { path, favorite });
    if (epoch !== connectionEpoch.current) throw new APIError("The favorite may have changed on the previous server. Refresh the project list before retrying.", 409);
    setProjects((current) => orderProjects(current.map((project) => project.path === path ? { ...project, favorite } : project)));
  }
  async function removeProject(path: string) {
    if (!conn.connected) throw new APIError("Connect to a CreateCode server before removing a project from the list.", 503, undefined, false);
    const epoch = connectionEpoch.current;
    await json<void>(`/projects${query({ path })}`, "DELETE");
    if (epoch !== connectionEpoch.current) throw new APIError("The project may have been removed on the previous server. Check the current project list before retrying.", 409);
    setProjects((current) => current.filter((project) => project.path !== path));
    setSessionProjects((current) => {
      const next: Record<string, string> = {};
      for (const [id, projectPath] of Object.entries(current)) if (projectPath !== path) next[id] = projectPath;
      return next;
    });
    setAssociatedProject((current) => current === path ? "" : current);
  }
  function closeNaming() {
    setNaming(null);
    setSessionRenameError("");
  }
  async function renameProject(project: Project, name: string) {
    if (!name) return;
    setSessionRenameBusy(true);
    setSessionRenameError("");
    try {
      await json<unknown>("/projects", "POST", { path: project.path, name });
      setNaming(null);
      await refresh();
    } catch (reason) {
      setSessionRenameError(errorText(reason));
    } finally { setSessionRenameBusy(false); }
  }
  async function confirmRemoveProject(project: Project) {
    setRemovingProjectBusy(true);
    try { await removeProject(project.path); setRemovingProject(null); }
    catch (reason) { setError(errorText(reason)); }
    finally { setRemovingProjectBusy(false); }
  }
  async function changeProjectAssociation(projectPath: string) {
    if (activeTab?.kind !== "session" || currentRun || associationSaving) return;
    const sessionID = activeTab.sessionId;
    setAssociationSaving(true);
    setAssociationError("");
    try {
      const result = projectPath
        ? await json<{ projectPath: string }>(`/sessions/${encodeURIComponent(sessionID)}/workspace-association`, "PUT", { projectPath })
        : await json<{ projectPath: string }>(`/sessions/${encodeURIComponent(sessionID)}/workspace-association`, "DELETE");
      if (activeSessionRef.current === sessionID) setAssociatedProject(result.projectPath || "");
      setSessionProjects((current) => ({ ...current, [sessionID]: result.projectPath || "" }));
    } catch (reason) {
      setAssociationError(`${t("The project of this thread was not changed.", "このスレッドのプロジェクトは変更されませんでした。")} ${errorText(reason)}`);
    } finally { setAssociationSaving(false); }
  }
  async function compactConversation(sessionID: string, focus: string): Promise<CompactResult> {
    const result = await request(`/sessions/${encodeURIComponent(sessionID)}/compact`, "POST", focus ? { focus } : {});
    return JSON.parse(result.body) as CompactResult;
  }
  async function closeTab(tabId: string) {
    const closing = prefs.appTabs.find((tab) => tab.id === tabId);
    if (closing?.kind === "new") {
      const draft = newDrafts[closing.sectionId];
      if (draft) {
        // A closed tab comes back for what was written in it, not for a folder alone.
        const meaningful = hasMeaningfulNewSectionDraft({ ...draft, cwd: "" }, resolvedModel);
        if (!meaningful) {
          const pendingTimer = newSectionSaveTimers.current.get(closing.sectionId);
          if (pendingTimer) {
            window.clearTimeout(pendingTimer);
            newSectionSaveTimers.current.delete(closing.sectionId);
          }
        }
        const pendingWrite = newSectionWriteQueues.current.get(closing.sectionId);
        if (pendingWrite) await pendingWrite.catch(() => {});
        const stored = newSectionRecoveryRecords.current.get(closing.sectionId) || newSectionRecoveries[closing.sectionId];
        const current = stored?.record;
        if (current && current.phase !== "draft") { setError(t("This New thread has an unresolved operation and cannot be closed safely.", "未確認の操作があるため、この新しいスレッドを安全に閉じられません。")); return; }
        if (meaningful) {
          if (newSectionRecoveryState !== "ready") { setError(t("This New thread cannot close until encrypted recovery is available.", "安全な下書き復元を利用できるまで、この新しいスレッドは閉じられません。")); return; }
          const record: NewSectionRecovery = {
            version: 1,
            sectionId: closing.sectionId,
            workspace: newSectionWorkspaceIdentity(draft, closing.sectionId),
            ...(draft.cwd ? { projectPath: draft.cwd } : {}),
            draft,
            phase: "draft",
            createdAt: current?.createdAt || new Date().toISOString(),
          };
          try { await persistNewSectionDraft(record); }
          catch (reason) { setError(`${t("This New thread stays open because its draft could not be saved.", "下書きを保存できなかったため、この新しいスレッドは開いたままにします。")} ${errorText(reason)}`); return; }
        } else {
          const recoveryId = newSectionRecoveryIds.current.get(closing.sectionId) || stored?.id;
          if (recoveryId) {
            try { await deleteNewSectionRecovery(recoveryId); }
            catch (reason) { setError(`${t("This New thread stays open because its saved draft could not be removed.", "保存した下書きを削除できなかったため、この新しいスレッドは開いたままにします。")} ${errorText(reason)}`); return; }
          }
          newSectionRecoveryIds.current.delete(closing.sectionId);
          newSectionRecoveryRecords.current.delete(closing.sectionId);
          newSectionWriteQueues.current.delete(closing.sectionId);
          setNewSectionRecoveries((value) => {
            if (!value[closing.sectionId]) return value;
            const next = { ...value };
            delete next[closing.sectionId];
            return next;
          });
        }
      }
    }
    if (prefs.activeTabId === tabId) setWorkOverlayOpen(false);
    setPrefs((value) => closeAppTab(value, tabId));
    requestAnimationFrame(() => {
      document.querySelector<HTMLButtonElement>("[role='tab'][data-tab-id][aria-selected='true']")?.focus();
    });
  }
  useEffect(() => {
    const tab = [...document.querySelectorAll<HTMLButtonElement>("[role='tab'][data-tab-id]")].find((button) => button.dataset.tabId === prefs.activeTabId);
    const box = tab?.closest(".app-tab");
    const reveal = () => box?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    reveal();
    const strip = tab?.closest(".app-tabs");
    if (!box || !strip || typeof ResizeObserver === "undefined") return;
    // A tab grows when its state gets a count. The open tab stays in view then, unless the user scrolled away from it.
    let inView = true;
    const scrolled = () => {
      const { left, right } = box.getBoundingClientRect(), edge = strip.getBoundingClientRect();
      inView = left >= edge.left - 1 && right <= edge.right + 1;
    };
    const observer = new ResizeObserver((entries) => { if (inView || entries.some((entry) => entry.target === strip)) reveal(); });
    observer.observe(strip);
    strip.querySelectorAll(".app-tab").forEach((item) => observer.observe(item));
    strip.addEventListener("scroll", scrolled, { passive: true });
    return () => { observer.disconnect(); strip.removeEventListener("scroll", scrolled); };
  }, [prefs.activeTabId, prefs.appTabs.length]);
  const tabStrip = useRef<HTMLDivElement | null>(null);
  useOverflowStrip(tabStrip, prefs.appTabs.length);
  /** A pane laid over the window closes when the destination changes. */
  function closeOverlays() {
    setWorkOverlayOpen(false);
    setMobileNavigationOpen(false);
  }
  function activateTab(tabId: string) {
    closeOverlays();
    setPrefs((value) => selectTab(value, tabId));
  }
  function insertCommand(name: string) {
    setDrafts((value) => ({ ...value, [activeDraftKey]: `/${name} ` }));
    setCommandIndex(0);
    setCommandMenuDismissed(false);
    requestAnimationFrame(() => composerRef.current?.focus());
  }
  function liveInjectionEntryFor(pending: NonNullable<typeof pendingLiveInjection.current>): LiveInjectionRecoveryEntry {
    const record: LiveInjectionRecovery = { version: 1, sessionID: pending.sessionID, runID: pending.runID, text: pending.text, key: pending.key, startedAt: pending.startedAt };
    return { id: pending.recoveryId, workspace: `session:${pending.sessionID}`, path: `live-injections/${pending.key}.json`, record };
  }
  async function removeLiveInjectionRecovery(entry: LiveInjectionRecoveryEntry) {
    await deleteLiveInjectionRecovery(entry.id);
    setLiveInjectionRecoveries((value) => {
      const remaining = (value[entry.record.sessionID] || []).filter((item) => item.id !== entry.id);
      if (remaining.length === (value[entry.record.sessionID] || []).length) return value;
      const next = { ...value };
      if (remaining.length) next[entry.record.sessionID] = remaining;
      else delete next[entry.record.sessionID];
      return next;
    });
    if (pendingLiveInjection.current?.recoveryId === entry.id) pendingLiveInjection.current = null;
  }
  async function inspectLiveInjection(entry: LiveInjectionRecoveryEntry) {
    if (liveInjectionOutcomeExpired(entry.record.startedAt)) {
      setError(t("This instruction’s idempotency status has expired. Review the Run history before sending it again.", "この指示の重複防止期限が切れています。再送する前に実行の履歴を確認してください。"));
      return "expired" as const;
    }
    const status = await json<{ state: string; httpStatus?: number }>(`/operations/inject/${encodeURIComponent(entry.record.key)}`);
    if (status.state !== "response-stored" || status.httpStatus === undefined) return status.state === "in-progress" ? "in-progress" as const : "unknown" as const;
    const draftKeyForSession = draftKey(conn.baseURL, entry.record.sessionID);
    if (status.httpStatus >= 200 && status.httpStatus < 300) {
      await removeLiveInjectionRecovery(entry);
      setDrafts((value) => value[draftKeyForSession] === entry.record.text ? { ...value, [draftKeyForSession]: "" } : value);
      setComposerNotices((value) => ({ ...value, [draftKeyForSession]: t("The active Run accepted this instruction. Check its history if the Run ended before the next model request.", "現在の実行がこの指示を受け付けました。次のモデル呼び出し前に実行が終了した場合は履歴を確認してください。") }));
      void refreshRunState();
      void reloadConversation(entry.record.sessionID);
      return "accepted" as const;
    }
    if (status.httpStatus >= 400 && status.httpStatus < 500) {
      await removeLiveInjectionRecovery(entry);
      return "rejected" as const;
    }
    return "unknown" as const;
  }
  async function checkRecoveredLiveInjection(entry: LiveInjectionRecoveryEntry) {
    if (sending) return;
    setSending(true);
    setError("");
    try {
      const outcome = await inspectLiveInjection(entry);
      if (outcome === "rejected") setError(t("The earlier instruction was rejected. Its text is retained; review the active Run before trying again.", "先の指示は拒否されました。文章は保持されています。再試行する前に現在の実行を確認してください。"));
      else if (outcome === "unknown" || outcome === "in-progress") setError(t("The instruction outcome is not confirmed. Keep it unchanged and inspect its original Run before continuing.", "指示の結果は未確認です。文章を変えず、続ける前に元の実行を確認してください。"));
    } catch (reason) {
      setError(t(`The instruction status could not be checked. Its encrypted recovery record is retained. ${errorText(reason)}`, `指示の状態を確認できませんでした。暗号化された復元記録は保持されています。${errorText(reason)}`));
    } finally {
      setSending(false);
    }
  }
  async function send(textOverride?: string) {

    const rawOutgoing = textOverride ?? draft;
    const outgoing = sessionAssist.expand(rawOutgoing);

    if (outgoing.trim() === "/rewind" && selectedImageAttachments.length === 0) {
      setDrafts((value) => value[activeDraftKey] === rawOutgoing ? { ...value, [activeDraftKey]: "" } : value);
      setRewindPickerOpen(true);
      return;
    }
    if ((!outgoing.trim() && selectedImageAttachments.length === 0) || !selected || sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || imageModelUnsupported) return;
    const sessionID = selected.id;
    const serverScope = conn.recoveryScope || conn.baseURL;
    const persisted = liveInjectionRecoveries[sessionID] || [];
    if (persisted.length > 1) {
      setError(t("This thread has conflicting encrypted live-instruction recovery records. Review the Run history before sending more work.", "このスレッドには競合する指示復元記録があります。追加送信する前に実行の履歴を確認してください。"));
      return;
    }
    const runtimePending = pendingLiveInjection.current?.sessionID === sessionID && pendingLiveInjection.current.server === serverScope ? pendingLiveInjection.current : null;
    const previousInjection = runtimePending || (persisted[0] ? {
      server: serverScope,
      sessionID,
      runID: persisted[0].record.runID,
      text: persisted[0].record.text,
      key: persisted[0].record.key,
      startedAt: persisted[0].record.startedAt,
      recoveryId: persisted[0].id,
    } : null);
    const previousEntry = persisted[0] || (runtimePending ? liveInjectionEntryFor(runtimePending) : null);
    const sameInjection = !!previousInjection && !!injectableRun && previousInjection.server === serverScope && previousInjection.sessionID === sessionID && previousInjection.runID === injectableRun.ID && previousInjection.text === outgoing;
    let injectionKey = "";
    if (previousInjection && previousEntry) {
      if (liveInjectionOutcomeExpired(previousInjection.startedAt)) {
        setError(t("This instruction’s idempotency status has expired. Review the Run history before sending it again.", "この指示の重複防止期限が切れています。再送する前に実行の履歴を確認してください。"));
        return;
      }
      let outcome: "accepted" | "rejected" | "unknown" | "in-progress" | "expired";
      try { outcome = await inspectLiveInjection(previousEntry); }
      catch (reason) {
        setError(t(`The earlier live instruction is unresolved. Keep its exact text and check the original Run before continuing. ${errorText(reason)}`, `先に送った実行中の指示は未確認です。元の実行を確認するまで文章を変えずに保管してください。${errorText(reason)}`));
        return;
      }
      if (outcome === "accepted") {
        if (outgoing === previousInjection.text) return;
        setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("A previous instruction was accepted by its Run. Its result is recorded in that Run’s history.", "先の指示は実行に受け付けられました。結果はその実行の履歴に記録されています。") }));
      } else if (outcome === "rejected") {
        if (outgoing === previousInjection.text) {
          setError(t("The earlier instruction was rejected. Its text is retained; review the active Run before trying again.", "先の指示は拒否されました。文章は保持されています。再試行する前に現在の実行を確認してください。"));
          return;
        }
      } else if (outcome === "unknown" && sameInjection) {
        injectionKey = previousInjection.key;
      } else {
        setError(outcome === "in-progress"
          ? t("The earlier instruction request is still in progress. Wait for its status before sending more work.", "先に送った指示の要求が処理中です。結果が出るまで追加送信を待ってください。")
          : t("The earlier instruction has no confirmed outcome. Restore its exact text and original Run to retry safely, or inspect that Run before continuing.", "先の指示の結果を確認できません。安全に再試行するには元の文章と実行に戻るか、その実行を確認してください。"));
        return;
      }
    }
    if (injectableRun) {
      if (liveInjectionRecoveryState !== "ready") {
        setError(liveInjectionRecoveryError || t("Encrypted recovery is still being checked. Wait before adding an instruction to this Run.", "暗号化された復元情報を確認中です。実行に指示を追加する前にお待ちください。"));
        return;
      }
      if (selectedImageAttachments.length > 0) {
        setError(t("Images cannot be added to a running instruction. Wait for the Run to finish before sending these attachments.", "実行中の指示には画像を追加できません。添付画像を送るには実行の終了を待ってください。"));
        return;
      }
      const key = injectionKey || crypto.randomUUID();
      const startedAt = injectionKey && previousInjection ? previousInjection.startedAt : new Date().toISOString();
      setSending(true);
      setError("");
      let entry = injectionKey && previousEntry ? previousEntry : null;
      let requestStarted = false;
      try {
        if (!entry) {
          const record: LiveInjectionRecovery = { version: 1, sessionID, runID: injectableRun.ID, text: outgoing, key, startedAt };
          const saved = await saveLiveInjectionRecovery(serverScope, record);
          entry = { id: saved.id, workspace: `session:${sessionID}`, path: `live-injections/${key}.json`, record };
          setLiveInjectionRecoveries((value) => ({ ...value, [sessionID]: [...(value[sessionID] || []).filter((item) => item.record.key !== key), entry!] }));
          pendingLiveInjection.current = { server: serverScope, sessionID, runID: injectableRun.ID, text: outgoing, key, startedAt, recoveryId: saved.id };
        }
        requestStarted = true;
        const result = await json<{ pending: number }>("/inject", "POST", { session: sessionID, runID: injectableRun.ID, text: outgoing }, { "Idempotency-Key": key });
        await removeLiveInjectionRecovery(entry);
        setInjectVersion((value) => value + 1);
        setDrafts((value) => value[activeDraftKey] === rawOutgoing ? { ...value, [activeDraftKey]: "" } : value);
        setComposerNotices((value) => ({ ...value, [activeDraftKey]: t(`The active Run accepted this instruction (${result.pending} waiting). It joins the conversation before the next model request. Check the Run history if it ends first.`, `現在の実行が指示を受け付けました（未処理 ${result.pending} 件）。次のモデル呼び出し前に会話へ追加されます。先に実行が終了した場合は履歴を確認してください。`) }));
        await refreshRunState();
        await reloadConversation(sessionID);
      } catch (reason) {
        if (!requestStarted) {
          setError(t(`The instruction was not sent because encrypted recovery could not be saved. Your text is retained. ${errorText(reason)}`, `暗号化された復元情報を保存できなかったため、指示は送信していません。文章は保持されています。${errorText(reason)}`));
          return;
        }
        try {
          const status = await inspectLiveInjection(entry!);
          if (status === "accepted") return;
          if (status === "rejected") {
            setError(t("The active Run rejected this instruction. Your draft is retained; review the Run before retrying.", "現在の実行はこの指示を拒否しました。下書きは保持されています。再試行する前に実行を確認してください。"));
            return;
          }
          setError(t(`The instruction outcome is unknown. Its text and idempotency key are saved securely; retry only on the same Run before the key expires. ${errorText(reason)}`, `指示の結果を確認できません。文章と冪等キーは暗号化して保存しました。期限内に同じ実行でだけ再試行してください。${errorText(reason)}`));
        } catch (statusError) {
          setError(t(`The instruction outcome is unknown. Its text and idempotency key are saved securely; do not send it to another Run. ${errorText(reason)}; status check: ${errorText(statusError)}`, `指示の結果を確認できません。文章と冪等キーは暗号化して保存しました。別の実行へ送らないでください。${errorText(reason)}（状態確認: ${errorText(statusError)}）`));
        }
      } finally {
        setSending(false);
      }
      return;
    }
    if (sendBlockedByRun) {
      setError(t("This Run is waiting to start or is a queued job. Wait for it to finish before sending another prompt.", "この実行は開始待ちかキュー実行中です。別の指示は実行の完了後に送ってください。"));
      return;
    }
    const goalError = goalPlanError(sessionGoalPlan);
    if (goalError) {
      setError(goalError === "goal-required" ? t("Enter a goal before enabling automatic continuation.", "自動続行するには目標を入力してください。") : goalError === "completion-required" ? t("Enter a completion check command before enabling automatic continuation.", "自動続行するには完了判定コマンドを入力してください。") : t("Choose between 2 and 100 turns.", "ターン数は2〜100で指定してください。"));
      return;
    }
    let requestedImageAttachments = selectedImageAttachments;

    const retryReusesImages = (() => {
      const earlier = pendingNewSectionPrompts.current.get(JSON.stringify([conn.baseURL, sessionID]));
      return !!earlier && earlier.original === rawOutgoing && earlier.safeToSend;
    })();
    if (!retryReusesImages && requestedImageAttachments.some((image) => image.pendingFile)) {

      setSending(true);
      try {
        const uploaded: ComposerImageAttachment[] = [];
        for (const image of requestedImageAttachments) {
          if (!image.pendingFile) { uploaded.push(image); continue; }
          const stored = await uploadToSession(sessionID, image.pendingFile);
          const next: ComposerImageAttachment = { path: stored.path, preview: image.preview };
          uploaded.push(next);
          setImageAttachmentsBySession((value) => ({ ...value, [sessionID]: (value[sessionID] || []).map((item) => item.path === image.path ? next : item) }));
        }
        requestedImageAttachments = uploaded;
      } catch (reason) {
        setError(t(`The image could not be uploaded, so the message was not sent. ${errorText(reason)}`, `画像をアップロードできなかったため、メッセージは送信していません。${errorText(reason)}`));
        return;
      } finally {

        setSending(false);
      }
    }
    const selectedImagePaths = requestedImageAttachments.filter((image) => !image.inlineData).map((image) => image.path);
    const submittedImageIds = requestedImageAttachments.map((image) => image.path);
    const selectedInlineImages = requestedImageAttachments.filter((image) => image.inlineData).map((image) => ({ id: image.path, name: image.path.split(/[\\/]/).filter(Boolean).at(-1) || "attached-image", data: image.inlineData!.data }));
    const displayPreviews = selectedPDFPreviews.filter((pdf) => !!pdf.draftBlock).map((pdf) => ({
      name: `${pdf.name}.page-1.png`,
      data: pdf.previewDataUrl.split(",", 2)[1] || "",
    }));
    const displayPreviewIds = selectedPDFPreviews.filter((pdf) => !!pdf.draftBlock).map((pdf) => pdf.path);
    const previewBytes = displayPreviews.reduce((total, preview) => total + Math.floor(preview.data.length * 3 / 4), 0);
    if (displayPreviews.some((preview) => Math.floor(preview.data.length * 3 / 4) > 10 * 1024 * 1024) || previewBytes > 20 * 1024 * 1024) {
      setError(t("PDF page previews are limited to 10 MiB each and 20 MiB combined.", "PDFのページプレビューは1件10 MiB、合計20 MiBまでです。"));
      return;
    }
    const submissionKey = JSON.stringify([conn.baseURL, sessionID]);
    const unresolved = pendingNewSectionPrompts.current.get(submissionKey);
    if (unresolved && !unresolved.safeToSend) {
      setError(t("The first message has an unknown outcome. Its saved content is retained, but sending remains blocked until the server confirms the operation.", "最初のメッセージの結果が不明です。内容は保持されていますが、サーバーで確認できるまで送信できません。"));
      return;
    }
    if (unresolved && unresolved.original !== rawOutgoing) {
      setError(t("A previous first message has an unknown outcome. Restore its exact text and mode to retry safely; do not submit a changed message until the run is verified.", "以前の最初のメッセージの結果が不明です。安全に再試行するには元の文章とモードに戻し、実行を確認するまで変更した内容を送信しないでください。"));
      return;
    }
    if (unresolved && JSON.stringify(unresolved.goalPlan) !== JSON.stringify(sessionGoalPlan)) {
      setError(t("A previous first message has an unknown outcome. Restore its exact goal settings before retrying.", "以前の最初のメッセージの結果が不明です。再試行する前に元の目標設定へ戻してください。"));
      return;
    }
    const pending = unresolved;
    const retryingCreatedPrompt = !!pending && pending.original === rawOutgoing && pending.safeToSend;
    const imagePaths = retryingCreatedPrompt ? pending.images : selectedImagePaths;
    const inlineImages = retryingCreatedPrompt ? pending.inlineImages : selectedInlineImages;
    const requestMode = pending?.mode || mode;
    const requestEffort = pending ? pending.effort : effort;
    const requestAgentName = pending?.agentName || prefs.agentsBySession[`${conn.baseURL}::${sessionID}`] || "";
    const requestGoalPlan = retryingCreatedPrompt
      ? { goal: pending.goal, done: pending.done, maxTurns: pending.maxTurns }
      : goalPlanRequest(sessionGoalPlan);
    const prompt = retryingCreatedPrompt ? pending.prompt : outgoing;
    const signature = JSON.stringify([sessionID, retryingCreatedPrompt ? rawOutgoing : prompt, requestMode, requestEffort, requestAgentName, imagePaths, inlineImages.map((image) => image.id), displayPreviewIds, requestGoalPlan]);
    if (retryingCreatedPrompt) submission.current = { signature, key: pending.key };
    else if (submission.current.signature !== signature)
      submission.current = { signature, key: crypto.randomUUID() };
    setSending(true);
    setError("");
    try {

      const mentionedPaths = retryingCreatedPrompt ? [] : mentionAttachmentPaths(prompt, sessionAssist.knownFiles);
      let finalPrompt = prompt;
      if (mentionedPaths.length) {
        try {
          const rendered = await json<{ rendered: string }>("/attachments/render", "POST", { cwd: selected.cwd, sessionID, paths: mentionedPaths, prompt });
          if (rendered.rendered) finalPrompt = rendered.rendered;
        } catch {
          setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("A mentioned file could not be attached, so its path is sent as text.", "指定したファイルを添付できなかったため、パスをそのまま文章として送信します。") }));
        }
      }
      await json(
        "/prompt",
        "POST",
        { sessionID, cwd: selected.cwd, prompt: finalPrompt, images: imagePaths, inlineImages: inlineImages.map(({ name, data }) => ({ name, data })), displayPreviews, mode: requestMode, effort: requestEffort, agentName: requestAgentName, goal: requestGoalPlan.goal, done: requestGoalPlan.done, maxTurns: requestGoalPlan.maxTurns, timeoutSeconds: runTimeoutSeconds(prefs.runTimeoutMinutes), async: true },
        { "Idempotency-Key": submission.current.key },
      );
      submission.current = { signature: "", key: "" };
      if (retryingCreatedPrompt) {
        pendingNewSectionPrompts.current.delete(submissionKey);
        if (pending.recoveryId) await deleteNewSectionRecovery(pending.recoveryId);
      }
      setDrafts((value) =>
        value[activeDraftKey] === rawOutgoing
          ? { ...value, [activeDraftKey]: "" }
          : value,
      );
      setImageAttachmentsBySession((value) => ({ ...value, [sessionID]: (value[sessionID] || []).filter((image) => !submittedImageIds.includes(image.path)) }));
      setPDFPreviewsBySession((value) => ({ ...value, [sessionID]: [] }));
      await refreshRunState();
      await reloadConversation(sessionID);
    } catch (e) {
      if (activeSessionRef.current === sessionID) {
        if (retryingCreatedPrompt) {
          try {
            const status = await json<{ state: string; httpStatus?: number }>(`/operations/prompt/${encodeURIComponent(pending.key)}`);
            if (status.state === "response-stored" && status.httpStatus !== undefined && status.httpStatus >= 200 && status.httpStatus < 300) {
              pendingNewSectionPrompts.current.delete(submissionKey);
              if (pending.recoveryId) await deleteNewSectionRecovery(pending.recoveryId);
              setDrafts((value) => ({ ...value, [activeDraftKey]: "" }));
              await refreshRunState();
              await reloadConversation(sessionID);
              return;
            }
          } catch {}
          pendingNewSectionPrompts.current.set(submissionKey, { ...pending, safeToSend: false });
          setError(`${t("The result of the first message is unknown. Its draft is kept, but it is not sent again automatically.", "最初のメッセージの結果が分かりません。下書きは残っていますが、自動では再送しません。")} ${errorText(e)}`);
        } else {
          setError(t(`Send failed; your draft is retained. ${errorText(e)}. Retrying this unchanged prompt reuses its idempotency key, so an accepted request is not submitted twice.`, `送信できませんでした。下書きは残っています。${errorText(e)}。同じ内容で再送すると同じ冪等キーを使うため、受け付け済みの要求が二重に送られることはありません。`));
        }
      }
    } finally {
      setSending(false);
    }
  }
  async function attachFiles(pathsToAttach = attachPaths) {
    const sessionID = selected?.id;
    const paths = pathsToAttach;
    if (!sessionID || !paths.length || attaching || !selected) return;
    const attachmentKey = activeDraftKey;
    const requestedDraft = draft;
    const imagePaths = paths.filter(isImageAttachmentPath);
    const pdfPaths = paths.filter(isPDFAttachmentPath);
    const officePaths = paths.filter(isOfficeAttachmentPath);
    const videoPaths = paths.filter(isVideoAttachmentPath);
    if (videoPaths.length) {
      setError(t("Use Add video preview to decode MP4 or WebM locally. The video itself is never uploaded.", "MP4／WebMは「動画プレビュー」から選択してください。動画本体はアップロードされません。"));
      return;
    }
    const textPaths = paths.filter((path) => !isImageAttachmentPath(path) && !isPDFAttachmentPath(path) && !isOfficeAttachmentPath(path));
    if (selectedPDFPreviews.length + pdfPaths.length > 4) {
      setError(t("Attach at most 4 PDF files per message.", "1つのメッセージに添付できるPDFは4件までです。"));
      return;
    }
    setAttaching(true);
    setComposerNotices((value) => ({ ...value, [attachmentKey]: "" }));
    setError("");
    try {
      const result = await json<{ rendered: string; parts?: Array<{ type: string; media_type?: string; data?: string }>; pdfs?: Array<{ path: string; data: string }> }>("/attachments/render", "POST", { cwd: selected.cwd, sessionID, paths: textPaths, images: imagePaths, pdfs: pdfPaths, offices: officePaths, prompt: requestedDraft });
      if ((draftsRef.current[attachmentKey] || "") !== requestedDraft) {
        setComposerNotices((value) => ({ ...value, [attachmentKey]: t("The draft changed while files were being read. Your text and paths were kept; attach again to include the files.", "ファイルの読み込み中に下書きが変更されました。文章とパスは保持されています。ファイルを含めるには再度添付してください。") }));
        return;
      }
      const imageParts = (result.parts || []).filter((part) => part.type === "image_base64" && part.data && part.media_type);
      if (imageParts.length !== imagePaths.length) throw new Error("The server did not return previews for every selected image.");
      if ((result.pdfs || []).length !== pdfPaths.length) throw new Error("The server did not return every selected PDF.");
      const { previewPDF } = pdfPaths.length ? await import("./features/conversation/pdfAttachment") : { previewPDF: undefined };
      const pdfPreviews: ComposerPDFPreview[] = pdfPaths.length && previewPDF ? await Promise.all((result.pdfs || []).map(async (file) => {
        const binary = atob(file.data);
        const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0));
        const preview = await previewPDF(bytes);
        const name = file.path.split(/[\\/]/).filter(Boolean).at(-1) || file.path;
        return { ...preview, path: file.path, name, draftBlock: pdfDraftBlock({ ...preview, name }) };
      })) : [];
      const pdfBytes = pdfPreviews.reduce((total, pdf) => total + pdf.byteLength, selectedPDFPreviews.reduce((total, pdf) => total + pdf.byteLength, 0));
      if (pdfBytes > 20 * 1024 * 1024) throw new Error(t("Attached PDFs exceed the 20 MiB total limit.", "添付するPDFの合計は20 MiBまでです。"));
      const scannedPDFImages: ComposerImageAttachment[] = pdfPreviews.filter((pdf) => !pdf.text.trim()).map((pdf) => {
        const image = {
          path: `browser-upload/${crypto.randomUUID()}/${pdf.name}.page-1.png`,
          preview: pdf.previewDataUrl,
          inlineData: { mediaType: "image/png", data: pdf.previewDataUrl.split(",", 2)[1] || "" },
        };
        pdf.imagePath = image.path;
        return image;
      });
      if (selectedImageAttachments.length + imagePaths.length + scannedPDFImages.length > 4) throw new Error(t("A message can contain at most 4 images or scanned PDF pages.", "1つのメッセージに添付できる画像・スキャンPDFのページは合計4件までです。"));
      const inlineSize = (base64: string) => Math.floor(base64.length * 3 / 4);
      const imageBytes = selectedImageAttachments.reduce((total, image) => total + inlineSize(image.inlineData?.data || image.preview.split(",", 2)[1] || ""), 0)
        + imageParts.reduce((total, part) => total + inlineSize(part.data || ""), 0)
        + scannedPDFImages.reduce((total, image) => total + inlineSize(image.inlineData?.data || ""), 0);
      if (imageBytes > 20 * 1024 * 1024) throw new Error(t("Attached images exceed the 20 MiB total limit.", "添付する画像の合計は20 MiBまでです。"));
      const pdfText = pdfPreviews.map((pdf) => pdf.draftBlock).filter((block): block is string => !!block);
      const rendered = [result.rendered, ...pdfText].filter((text) => text.trim()).join("\n\n");
      setDrafts((value) => (value[attachmentKey] || "") === requestedDraft ? { ...value, [attachmentKey]: rendered } : value);
      if (pdfPreviews.length) setPDFPreviewsBySession((value) => ({ ...value, [sessionID]: [...(value[sessionID] || []), ...pdfPreviews] }));
      if (pdfPreviews.some((pdf) => !pdf.text.trim())) {
        setComposerNotices((value) => ({ ...value, [attachmentKey]: t("A scanned PDF has no selectable text. Its first page was added as an image; OCR is unavailable and other pages are not included.", "スキャンPDFには選択できる文字がありません。1ページ目を画像として追加しました。OCRは未対応で、他のページは含まれていません。") }));
      }
      if (imagePaths.length || scannedPDFImages.length) {
        setImageAttachmentsBySession((value) => {
          const existing = value[sessionID] || [];
          const newPaths = [...imagePaths, ...scannedPDFImages.map((image) => image.path)];
          const next = existing.filter((image) => !newPaths.includes(image.path));
          return { ...value, [sessionID]: [...next, ...imagePaths.map((path, index) => ({ path, preview: `data:${imageParts[index].media_type};base64,${imageParts[index].data}` })), ...scannedPDFImages] };
        });
      }
      setAttachPaths((value) => value.filter((path) => !paths.includes(path)));
    } catch (e) {
      setError(t(`Attaching files failed. ${errorText(e)}`, `ファイルを添付できませんでした。${errorText(e)}`));
    } finally {
      setAttaching(false);
    }
  }
  function removePDFPreview(pdf: ComposerPDFPreview) {
    if (!selected) return;
    setPDFPreviewsBySession((value) => ({
      ...value,
      [selected.id]: (value[selected.id] || []).filter((item) => item.path !== pdf.path),
    }));
    if (pdf.imagePath) {
      setImageAttachmentsBySession((value) => ({
        ...value,
        [selected.id]: (value[selected.id] || []).filter((image) => image.path !== pdf.imagePath),
      }));
    }
    if (pdf.draftBlock) {
      const result = removeDraftBlock(draftsRef.current[activeDraftKey] || "", pdf.draftBlock);
      if (result.removed) {
        setDrafts((value) => ({ ...value, [activeDraftKey]: result.draft }));
      } else {
        setComposerNotices((value) => ({
          ...value,
          [activeDraftKey]: t("The PDF preview was removed, but its extracted text was edited and remains in the draft.", "PDFプレビューを削除しました。抽出した文章は編集済みのため、下書きに残しています。"),
        }));
      }
    }
    const scannedNotice = t("A scanned PDF has no selectable text. Its first page was added as an image; OCR is unavailable and other pages are not included.", "スキャンPDFには選択できる文字がありません。1ページ目を画像として追加しました。OCRは未対応で、他のページは含まれていません。");
    if (!selectedPDFPreviews.some((item) => item.path !== pdf.path && !item.text.trim())
      && composerNotices[activeDraftKey] === scannedNotice) {
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: "" }));
    }
  }
  async function openAttachmentPicker() {
    if (!selected || sending || attaching) return;
    const openFile = window.wails?.Dialogs?.OpenFile;
    if (!openFile) {
      const input = attachmentFileInputRef.current;
      if (!input) return;
      try {

        input.click();
      } catch (reason) {
        setComposerNotices((value) => ({ ...value, [activeDraftKey]: t(`The file picker could not open: ${errorText(reason)}`, `ファイル選択を開けませんでした：${errorText(reason)}`) }));
      }
      return;
    }
    try {
      const result = await openFile({
        Title: t("Attach files or images", "ファイル・画像を添付"),
        ButtonText: t("Open", "開く"),
        Directory: selected.cwd,
        AllowsMultipleSelection: true,
        AllowsOtherFiletypes: true,
        Filters: [
          { DisplayName: t("Text, image, PDF, and Office Open XML files", "テキスト・画像・PDF・Office Open XMLファイル"), Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif;*.pdf;*.docx;*.xlsx;*.pptx;*.txt;*.md;*.markdown;*.json;*.jsonc;*.yaml;*.yml;*.toml;*.xml;*.html;*.css;*.js;*.jsx;*.ts;*.tsx;*.go;*.rs;*.py;*.java;*.cs;*.c;*.h;*.cpp;*.sh;*.ps1;*.sql;*.csv" },
          { DisplayName: t("All files", "すべてのファイル"), Pattern: "*.*" },
        ],
      });
      const chosen = (Array.isArray(result) ? result : [result]).filter(Boolean);
      if (!chosen.length) return;
      const relativePaths = chosen.map((path) => workspaceRelativeAttachmentPath(path, selected.cwd));
      if (relativePaths.some((path) => path === null)) {
        setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("Choose files inside this thread's workspace. Files outside it cannot be attached.", "このスレッドの作業フォルダ内のファイルを選択してください。フォルダ外のファイルは添付できません。") }));
        return;
      }
      const paths = [...new Set([...attachPaths, ...relativePaths as string[]])];
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: "" }));
      setAttachPaths(paths);
      void attachFiles(paths);
    } catch (reason) {
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: t(`The file picker could not open: ${errorText(reason)}`, `ファイル選択を開けませんでした：${errorText(reason)}`) }));
    }
  }
  async function openNewSectionAttachmentPicker() {
    if (!activeTab || activeTab.kind !== "new" || !activeNewDraft || !activeNewDraft.cwd.trim() || sending || newSectionRecoveryState !== "ready") return;
    const openFile = window.wails?.Dialogs?.OpenFile;
    if (!openFile) {
      setError(t("The project file picker is available in the CreateCode desktop app.", "プロジェクト内のファイル選択はCreateCodeデスクトップアプリで利用できます。"));
      return;
    }
    try {
      const result = await openFile({
        Title: t("Attach project files", "プロジェクトのファイルを添付"),
        ButtonText: t("Open", "開く"),
        Directory: activeNewDraft.cwd,
        AllowsMultipleSelection: true,
        AllowsOtherFiletypes: true,
        Filters: [
          { DisplayName: t("Text, image, PDF, and Office Open XML files", "テキスト・画像・PDF・Office Open XMLファイル"), Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif;*.pdf;*.docx;*.xlsx;*.pptx;*.txt;*.md;*.markdown;*.json;*.jsonc;*.yaml;*.yml;*.toml;*.xml;*.html;*.css;*.js;*.jsx;*.ts;*.tsx;*.go;*.rs;*.py;*.java;*.cs;*.c;*.h;*.cpp;*.sh;*.ps1;*.sql;*.csv" },
          { DisplayName: t("All files", "すべてのファイル"), Pattern: "*.*" },
        ],
      });
      const chosen = (Array.isArray(result) ? result : [result]).filter(Boolean);
      if (!chosen.length) return;
      const relativePaths = chosen.map((path) => workspaceRelativeAttachmentPath(path, activeNewDraft.cwd));
      if (relativePaths.some((path) => path === null)) throw new Error(t("Choose files inside the selected project folder.", "選択中のプロジェクトフォルダ内のファイルを選択してください。"));
      const paths = [...new Set([...newSectionAttachmentPaths(activeNewDraft.files), ...relativePaths as string[]])];
      if (paths.length > 20) throw new Error(t("Attach up to 20 project files.", "プロジェクトファイルは20件まで添付できます。"));
      const uploadedImageCount = (activeNewDraft.attachments || []).filter((item) => item.kind === "image").length;
      if (uploadedImageCount + paths.filter(isImageAttachmentPath).length > 4) throw new Error(t("Attach up to 4 images to the first message.", "最初のメッセージには画像を4件まで添付できます。"));
      setNewDrafts((current) => ({ ...current, [activeTab.sectionId]: { ...activeNewDraft, files: encodeNewSectionAttachmentPaths(paths) } }));
    } catch (reason) {
      setError(errorText(reason));
    }
  }
  async function attachBrowserFilesToNewSection(files: File[]) {
    if (!activeTab || activeTab.kind !== "new" || !activeNewDraft || sending || attaching || !files.length) return;
    if (files.length > 20) { setError(t("Choose up to 20 files at a time.", "一度に選択できるファイルは20件までです。")); return; }
    const sectionId = activeTab.sectionId;
    const existing = activeNewDraft.attachments || [];
    const imageTypes = new Map<string, string>([[".png", "image/png"], [".jpg", "image/jpeg"], [".jpeg", "image/jpeg"], [".webp", "image/webp"], [".gif", "image/gif"]]);
    const unsupported = new Set([".doc", ".xls", ".ppt", ".odt", ".ods", ".odp", ".docm", ".xlsm", ".pptm"]);
    const added: NewSectionAttachment[] = [];
    let textBytes = existing.reduce((sum, item) => sum + (item.kind === "text" ? new TextEncoder().encode(item.text).byteLength : item.kind === "image" && item.promptText ? new TextEncoder().encode(item.promptText).byteLength : 0), 0);
    let officeBytes = existing.filter((item) => item.kind === "office").reduce((sum, item) => sum + Math.floor(item.data.length * 3 / 4), 0);
    const existingProjectOfficeCount = newSectionAttachmentPaths(activeNewDraft.files).filter(isOfficeAttachmentPath).length;
    const existingVideoCount = existing.filter((item) => item.kind === "image" && /\.(?:mp4|webm) · four-frame preview$/i.test(item.name)).length;
    const selectedVideoCount = files.filter((file) => isVideoAttachmentPath(file.name)).length;
    if (selectedVideoCount + existingVideoCount > 1) { setError(t("Choose one video at a time so its preview can be reviewed.", "プレビューを確認できるよう、動画は1件ずつ選択してください。")); return; }
    setAttaching(true);
    setError("");
    try {
      for (const file of files) {
        const extension = `.${file.name.split(".").at(-1) || ""}`.toLowerCase();
        if (unsupported.has(extension)) throw new Error(t(`${file.name}: legacy, macro-enabled, and OpenDocument Office formats are not supported. Choose DOCX, XLSX, or PPTX.`, `${file.name}：旧形式・マクロ有効形式・OpenDocument形式のOfficeファイルには対応していません。DOCX・XLSX・PPTXを選択してください。`));
        if (isOfficeAttachmentPath(file.name)) {
          if (file.size > 20 * 1024 * 1024) throw new Error(t(`${file.name}: Office files are limited to 20 MiB each.`, `${file.name}：Officeファイルは1件20 MiBまでです。`));
          officeBytes += file.size;
          const officeCount = existingProjectOfficeCount + existing.filter((item) => item.kind === "office").length + added.filter((item) => item.kind === "office").length;
          if (officeCount >= 8 || officeBytes > 20 * 1024 * 1024) throw new Error(t("Office attachments are limited to 8 files and 20 MiB total.", "Office添付は8ファイル、合計20 MiBまでです。"));
          added.push({ id: crypto.randomUUID(), name: file.name, kind: "office", data: toBase64(new Uint8Array(await file.arrayBuffer())) });
          continue;
        }
        if (isVideoAttachmentPath(file.name)) {
          if (file.size > 250 * 1024 * 1024) throw new Error(t(`${file.name}: video files are limited to 250 MiB.`, `${file.name}：動画は1件250 MiBまでです。`));
          const preview = await previewVideo(file);
          const previewData = preview.preview.split(",", 2)[1];
          if (!previewData) throw new Error(t(`${file.name}: its video preview could not be prepared.`, `${file.name}：動画プレビューを準備できませんでした。`));
          const description = `Duration: ${preview.duration.toFixed(1)} seconds. Four evenly spaced frames are attached as one contact sheet. Raw video was not uploaded.`;
          textBytes += new TextEncoder().encode(description).byteLength;
          if (textBytes > 5 * 1024 * 1024) throw new Error(t("Attached text and video details exceed the 5 MiB total limit.", "テキストと動画情報の合計は5 MiBまでです。"));
          added.push({ id: crypto.randomUUID(), name: `${file.name} · four-frame preview`, kind: "image", mediaType: "image/jpeg", data: previewData, promptText: `### Video preview: ${file.name}\n${description}` });
          continue;
        }
        const mediaType = imageTypes.get(extension);
        if (mediaType) {
          if (file.size > 10 * 1024 * 1024) throw new Error(t(`${file.name}: images are limited to 10 MiB each.`, `${file.name}：画像は1件10 MiBまでです。`));
          if (file.type && file.type !== mediaType) throw new Error(t(`${file.name}: the file type does not match its extension.`, `${file.name}：拡張子とファイル形式が一致しません。`));
          const data = toBase64(new Uint8Array(await file.arrayBuffer()));
          added.push({ id: crypto.randomUUID(), name: file.name, kind: "image", mediaType: mediaType as "image/png" | "image/jpeg" | "image/webp" | "image/gif", data });
          continue;
        }
        if (extension === ".pdf") {
          const { MAX_PDF_BYTES, previewPDF } = await import("./features/conversation/pdfAttachment");
          if (file.size > MAX_PDF_BYTES) throw new Error(t(`${file.name}: PDF files are limited to 10 MiB each.`, `${file.name}：PDFは1件10 MiBまでです。`));
          const preview = await previewPDF(new Uint8Array(await file.arrayBuffer()));
          const block = pdfDraftBlock({ ...preview, name: file.name });
          if (block) {
            const size = new TextEncoder().encode(block).byteLength;
            textBytes += size;
            if (textBytes > 5 * 1024 * 1024) throw new Error(t("Attached text and PDF extraction exceed the 5 MiB total limit.", "テキストとPDF抽出内容の合計は5 MiBまでです。"));
            added.push({ id: crypto.randomUUID(), name: file.name, kind: "text", text: block });
          } else {
            const [header, data] = preview.previewDataUrl.split(",", 2);
            if (!data || !header.startsWith("data:image/png;base64")) throw new Error(t(`${file.name}: its first-page preview could not be prepared.`, `${file.name}：1ページ目のプレビューを準備できませんでした。`));
            added.push({ id: crypto.randomUUID(), name: `${file.name} · first page`, kind: "image", mediaType: "image/png", data });
          }
          continue;
        }
        if (file.size > 1024 * 1024) throw new Error(t(`${file.name}: text and code files are limited to 1 MiB each.`, `${file.name}：テキストとコードは1件1 MiBまでです。`));
        textBytes += file.size;
        if (textBytes > 5 * 1024 * 1024) throw new Error(t("Attached text files exceed the 5 MiB total limit.", "添付するテキストの合計は5 MiBまでです。"));
        const text = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
        if (/[\u0000-\u0008\u000b\u000e-\u001f\u007f]/.test(text)) throw new Error(t(`${file.name}: this is not supported UTF-8 text or code.`, `${file.name}：対応しているUTF-8テキスト／コードではありません。`));
        added.push({ id: crypto.randomUUID(), name: file.name, kind: "text", text });
      }
      const next = [...existing, ...added];
      const pathImages = newSectionAttachmentPaths(activeNewDraft.files).filter(isImageAttachmentPath).length;
      const uploadedImages = next.filter((item): item is Extract<NewSectionAttachment, { kind: "image" }> => item.kind === "image");
      if (pathImages + uploadedImages.length > 4) throw new Error(t("A first message can contain up to 4 images, including scanned PDF previews.", "最初のメッセージにはスキャンPDFのプレビューを含め画像を4件まで添付できます。"));
      const imageBytes = uploadedImages.reduce((sum, image) => sum + Math.floor(image.data.length * 3 / 4), 0);
      if (imageBytes > 20 * 1024 * 1024) throw new Error(t("Attached images exceed the 20 MiB total limit.", "添付画像の合計は20 MiBまでです。"));
      if (next.length > 20) throw new Error(t("Keep the first-message attachments to 20 files or fewer.", "最初のメッセージの添付は20件までです。"));
      setNewDrafts((value) => ({ ...value, [sectionId]: { ...(value[sectionId] || activeNewDraft), attachments: next } }));
    } catch (reason) {
      setError(t(`File attachment failed. ${errorText(reason)}`, `ファイルの添付に失敗しました。${errorText(reason)}`));
    } finally {
      setAttaching(false);
    }
  }
  async function attachBrowserFiles(files: File[]) {
    if (!selected || sending || attaching || files.length === 0) return;
    if (files.length > 20) {
      setError(t("Choose up to 20 files at a time.", "一度に選択できるファイルは20件までです。"));
      return;
    }
    if (files.filter((file) => isVideoAttachmentPath(file.name)).length > 1) {
      setError(t("Choose one video at a time so its preview can be reviewed.", "プレビューを確認できるよう、動画は1件ずつ選択してください。"));
      return;
    }
    const imageTypes = new Map([
      [".png", "image/png"], [".jpg", "image/jpeg"], [".jpeg", "image/jpeg"], [".webp", "image/webp"], [".gif", "image/gif"],
    ]);
    const unsupportedDocumentExtensions = new Set([".doc", ".xls", ".ppt", ".odt", ".ods", ".odp", ".docm", ".xlsm", ".pptm"]);
    const textBlocks: string[] = [];
    const newImages: ComposerImageAttachment[] = [];
    const newPDFPreviews: ComposerPDFPreview[] = [];
    const officeFiles: Array<{ name: string; data: string }> = [];
    let officeBytes = 0;
    let textBytes = 0;
    let pdfBytes = 0;
    let pdfCount = 0;
    try {
      for (const file of files) {
        const extension = `.${file.name.split(".").at(-1) || ""}`.toLowerCase();
        if (unsupportedDocumentExtensions.has(extension)) throw new Error(t(`${file.name}: supported Office files are DOCX, XLSX, and PPTX. Legacy, macro-enabled, and OpenDocument formats are not supported.`, `${file.name}：対応するOffice形式はDOCX・XLSX・PPTXです。旧形式・マクロ有効形式・OpenDocument形式には対応していません。`));
        if (isOfficeAttachmentPath(file.name)) {
          if (file.size > 20 * 1024 * 1024) throw new Error(t(`${file.name}: Office files are limited to 20 MiB each.`, `${file.name}：Officeファイルは1件20 MiBまでです。`));
          officeBytes += file.size;
          if (officeFiles.length >= 8 || officeBytes > 20 * 1024 * 1024) throw new Error(t("Office attachments are limited to 8 files and 20 MiB total.", "Office添付は8ファイル、合計20 MiBまでです。"));
          officeFiles.push({ name: file.name, data: toBase64(new Uint8Array(await file.arrayBuffer())) });
          continue;
        }
        if (isVideoAttachmentPath(file.name)) {
          const preview = await previewVideo(file);
          const path = `browser-upload/${crypto.randomUUID()}/${file.name}.frames.jpg`;
          newImages.push({ path, preview: preview.preview, inlineData: { mediaType: "image/jpeg", data: preview.preview.split(",", 2)[1] || "" } });
          textBlocks.push(`### Video preview: ${file.name}\nDuration: ${preview.duration.toFixed(1)} seconds. Four evenly spaced frames are attached as one contact sheet. Raw video was not uploaded.`);
          continue;
        }
        if (extension === ".pdf") {
          const { MAX_PDF_BYTES, previewPDF } = await import("./features/conversation/pdfAttachment");
          pdfCount += 1;
          pdfBytes += file.size;
          if (selectedPDFPreviews.length + pdfCount > 4) throw new Error(t("Attach at most 4 PDF files per message.", "1つのメッセージに添付できるPDFは4件までです。"));
          if (file.size > MAX_PDF_BYTES) throw new Error(t(`${file.name}: PDF files are limited to 10 MiB each.`, `${file.name}：PDFは1件10 MiBまでです。`));
          const preview = await previewPDF(new Uint8Array(await file.arrayBuffer()));
          if (pdfBytes + selectedPDFPreviews.reduce((total, item) => total + item.byteLength, 0) > 20 * 1024 * 1024) throw new Error(t("Attached PDFs exceed the 20 MiB total limit.", "添付するPDFの合計は20 MiBまでです。"));
          const pdfPreview: ComposerPDFPreview = {
            ...preview,
            path: `browser-upload/${crypto.randomUUID()}/${file.name}`,
            name: file.name,
            draftBlock: pdfDraftBlock({ ...preview, name: file.name }),
          };
          if (pdfPreview.draftBlock) textBlocks.push(pdfPreview.draftBlock);
          else {
            const imagePath = `browser-upload/${crypto.randomUUID()}/${file.name}.page-1.png`;
            pdfPreview.imagePath = imagePath;
            newImages.push({ path: imagePath, preview: preview.previewDataUrl, inlineData: { mediaType: "image/png", data: preview.previewDataUrl.split(",", 2)[1] || "" } });
          }
          newPDFPreviews.push(pdfPreview);
          continue;
        }
        const imageType = imageTypes.get(extension);
        if (imageType) {
          if (file.size > 10 * 1024 * 1024) throw new Error(t(`${file.name}: images are limited to 10 MiB each.`, `${file.name}：画像は1件10 MiBまでです。`));
          if (file.type && file.type !== imageType) throw new Error(t(`${file.name}: the file type does not match its image extension.`, `${file.name}：拡張子と画像形式が一致しません。`));
          const dataUrl = await new Promise<string>((resolve, reject) => {
            const reader = new FileReader();
            reader.onerror = () => reject(new Error(t(`Could not read ${file.name}.`, `${file.name}を読み込めませんでした。`)));
            reader.onload = () => typeof reader.result === "string" ? resolve(reader.result) : reject(new Error(t(`Could not read ${file.name}.`, `${file.name}を読み込めませんでした。`)));
            reader.readAsDataURL(file);
          });
          const separator = dataUrl.indexOf(",");
          if (separator < 0) throw new Error(t(`${file.name}: the selected image could not be prepared.`, `${file.name}：画像を準備できませんでした。`));
          if (conn.web) {

            newImages.push({ path: `pending-upload/${crypto.randomUUID()}/${file.name}`, preview: dataUrl, pendingFile: file });
            continue;
          }
          newImages.push({ path: `browser-upload/${crypto.randomUUID()}/${file.name}`, preview: dataUrl, inlineData: { mediaType: imageType, data: dataUrl.slice(separator + 1) } });
          continue;
        }
        if (file.size > 1024 * 1024) throw new Error(t(`${file.name}: text and code files are limited to 1 MiB each.`, `${file.name}：テキストとコードは1件1 MiBまでです。`));
        textBytes += file.size;
        if (textBytes > 5 * 1024 * 1024) throw new Error(t("Attached text files exceed the 5 MiB total limit.", "添付するテキストの合計は5 MiBまでです。"));
        const content = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
        if (/[\u0000-\u0008\u000b\u000e-\u001f\u007f]/.test(content)) throw new Error(t(`${file.name}: this is not a supported UTF-8 text or code file.`, `${file.name}：対応しているUTF-8テキスト／コード形式ではありません。`));
        textBlocks.push(`### Included: ${file.name}\n\`\`\`\n${content.replace(/\r\n/g, "\n").replace(/\n+$/, "")}\n\`\`\``);
      }
      if (selectedImageAttachments.length + newImages.length > 4) throw new Error(t("A message can contain at most 4 images.", "1つのメッセージに添付できる画像は4件までです。"));
      const imageBytes = [...selectedImageAttachments, ...newImages].reduce((total, image) => {
        const base64 = image.inlineData?.data || image.preview.split(",", 2)[1] || "";
        return total + Math.floor(base64.length * 3 / 4);
      }, 0);
      if (imageBytes > 20 * 1024 * 1024) throw new Error(t("Attached images exceed the 20 MiB total limit.", "添付する画像の合計は20 MiBまでです。"));
      if (textBlocks.length) {
        const addition = textBlocks.join("\n\n");
        setDrafts((value) => {
          const current = value[activeDraftKey] || "";
          return { ...value, [activeDraftKey]: `${current.trimEnd()}${current.trim() ? "\n\n" : ""}${addition}` };
        });
      }
      if (officeFiles.length) {
        const extracted = await json<{ rendered: string }>("/attachments/render", "POST", { cwd: selected.cwd, sessionID: selected.id, officeFiles, prompt: "" });
        if (extracted.rendered.trim()) setDrafts((value) => {
          const current = value[activeDraftKey] || "";
          return { ...value, [activeDraftKey]: `${current.trimEnd()}${current.trim() ? "\n\n" : ""}${extracted.rendered}` };
        });
      }
      if (newImages.length) setImageAttachmentsBySession((value) => ({ ...value, [selected.id]: [...(value[selected.id] || []), ...newImages] }));
      if (newPDFPreviews.length) setPDFPreviewsBySession((value) => ({ ...value, [selected.id]: [...(value[selected.id] || []), ...newPDFPreviews] }));
      if (newPDFPreviews.some((pdf) => !pdf.text.trim())) setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("A scanned PDF has no selectable text. Its first page was added as an image; OCR is unavailable and other pages are not included.", "スキャンPDFには選択できる文字がありません。1ページ目を画像として追加しました。OCRは未対応で、他のページは含まれていません。") }));
      setError("");
      requestAnimationFrame(() => composerRef.current?.focus());
    } catch (reason) {
      setError(t(`File attachment failed. ${errorText(reason)}`, `ファイルの添付に失敗しました。${errorText(reason)}`));
    }
  }
  function sessionAttachBlockedReason(): string {
    if (!selected) return t("Select a thread before attaching files.", "スレッドを選択してからファイルを添付してください。");
    if (sending) return t("Wait for this message to finish before attaching files.", "送信が完了してからファイルを添付してください。");
    if (attaching) return t("Files are already being read. Wait before attaching more.", "ファイルを読み込み中です。完了してから追加してください。");
    return "";
  }
  function newSectionAttachBlockedReason(): string {
    if (!activeTab || activeTab.kind !== "new" || !activeNewDraft) return t("Open a New thread to attach files.", "新しいスレッドを開いてからファイルを添付してください。");
    if (sending) return t("Wait for this task to start before attaching files.", "タスクの開始を待ってからファイルを添付してください。");
    if (attaching) return t("Files are already being read. Wait before attaching more.", "ファイルを読み込み中です。完了してから追加してください。");
    const conflict = newSectionRecoveryConflicts[activeTab.sectionId];
    if (conflict) return conflict;
    if (newSectionRecoveryState !== "ready") return t("Secure draft recovery must be ready before attaching files.", "下書きの安全な復元を利用できるまでファイルを添付できません。");
    return "";
  }
  function handleSessionComposerPaste(event: ReactClipboardEvent<HTMLTextAreaElement>) {
    const files = extractTransferFiles(event.clipboardData);
    if (!files.length) return;
    event.preventDefault();
    const reason = sessionAttachBlockedReason();
    if (reason) {
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: reason }));
      return;
    }
    setComposerNotices((value) => value[activeDraftKey] ? { ...value, [activeDraftKey]: "" } : value);
    void attachBrowserFiles(files);
  }
  function handleNewSectionComposerPaste(event: ReactClipboardEvent<HTMLTextAreaElement>) {
    const files = extractTransferFiles(event.clipboardData);
    if (!files.length || activeTab?.kind !== "new") return;
    event.preventDefault();
    const sectionId = activeTab.sectionId;
    const reason = newSectionAttachBlockedReason();
    if (reason) {
      setNewSectionNotices((value) => ({ ...value, [sectionId]: reason }));
      return;
    }
    setNewSectionNotices((value) => value[sectionId] ? { ...value, [sectionId]: "" } : value);
    void attachBrowserFilesToNewSection(files);
  }
  function handleSessionComposerDragEnter(event: ReactDragEvent<HTMLDivElement>) {
    if (!transferHasFiles(event.dataTransfer)) return;
    event.preventDefault();
    sessionDropDepth.current += 1;
    setSessionDropActive(true);
  }
  function handleSessionComposerDragOver(event: ReactDragEvent<HTMLDivElement>) {
    if (!transferHasFiles(event.dataTransfer)) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "copy";
  }
  function handleSessionComposerDragLeave() {
    if (sessionDropDepth.current === 0) return;
    sessionDropDepth.current = Math.max(0, sessionDropDepth.current - 1);
    if (sessionDropDepth.current === 0) setSessionDropActive(false);
  }
  function handleSessionComposerDrop(event: ReactDragEvent<HTMLDivElement>) {
    if (!transferHasFiles(event.dataTransfer)) return;
    event.preventDefault();
    sessionDropDepth.current = 0;
    setSessionDropActive(false);
    const files = extractTransferFiles(event.dataTransfer);
    if (!files.length) return;
    const reason = sessionAttachBlockedReason();
    if (reason) {
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: reason }));
      return;
    }
    setComposerNotices((value) => value[activeDraftKey] ? { ...value, [activeDraftKey]: "" } : value);
    void attachBrowserFiles(files);
  }
  function handleNewSectionComposerDragEnter(event: ReactDragEvent<HTMLDivElement>) {
    if (!transferHasFiles(event.dataTransfer)) return;
    event.preventDefault();
    newSectionDropDepth.current += 1;
    setNewSectionDropActive(true);
  }
  function handleNewSectionComposerDragOver(event: ReactDragEvent<HTMLDivElement>) {
    if (!transferHasFiles(event.dataTransfer)) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "copy";
  }
  function handleNewSectionComposerDragLeave() {
    if (newSectionDropDepth.current === 0) return;
    newSectionDropDepth.current = Math.max(0, newSectionDropDepth.current - 1);
    if (newSectionDropDepth.current === 0) setNewSectionDropActive(false);
  }
  function handleNewSectionComposerDrop(event: ReactDragEvent<HTMLDivElement>) {
    if (!transferHasFiles(event.dataTransfer)) return;
    event.preventDefault();
    newSectionDropDepth.current = 0;
    setNewSectionDropActive(false);
    const files = extractTransferFiles(event.dataTransfer);
    if (!files.length || activeTab?.kind !== "new") return;
    const sectionId = activeTab.sectionId;
    const reason = newSectionAttachBlockedReason();
    if (reason) {
      setNewSectionNotices((value) => ({ ...value, [sectionId]: reason }));
      return;
    }
    setNewSectionNotices((value) => value[sectionId] ? { ...value, [sectionId]: "" } : value);
    void attachBrowserFilesToNewSection(files);
  }
  async function cancelQueued(runId: string) {
    try {
      await json(`/runs/${encodeURIComponent(runId)}/cancel`, "POST", {});
      await refreshRunState();
    } catch (e) {
      setError(t(`Cancelling the queued prompt failed. ${errorText(e)}`, `待機中の指示を取り消せませんでした。${errorText(e)}`));
      await refreshRunState();
    }
  }
  async function cancelRun(runId: string) {
    try {
      await json(`/runs/${encodeURIComponent(runId)}/cancel`, "POST", {});
      await refreshRunState();
    } catch (e) {
      setError(t(`Stopping the run failed. ${errorText(e)}`, `実行を停止できませんでした。${errorText(e)}`));
      await refreshRunState();
    }
  }
  async function resumeRun(runId: string) {
    if (resumingRunId) return;
    setResumingRunId(runId);
    try {
      await json(`/runs/${encodeURIComponent(runId)}/resume`, "POST", {});
      await refreshRunState();
    } catch (e) {
      setError(t(`Resuming the recorded goal failed. ${errorText(e)}`, `記録された目標から再開できませんでした。${errorText(e)}`));
      await refreshRunState();
    } finally {
      setResumingRunId("");
    }
  }
  async function retryRun(runId: string) {
    if (retryingRunId) return;
    setRetryingRunId(runId);
    try {

      await json(`/runs/${encodeURIComponent(runId)}/retry`, "POST", {}, { "Idempotency-Key": `retry:${runId}:${crypto.randomUUID()}` });
      await refreshRunState();
    } catch (e) {
      setError(t(`Retrying the run failed. ${errorText(e)}`, `実行の再試行に失敗しました。${errorText(e)}`));
      await refreshRunState();
    } finally {
      setRetryingRunId("");
    }
  }

  async function interruptRun(run: Run) {
    setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("Stopping the run. Your draft and the changes made so far are kept.", "実行を止めています。下書きとここまでの変更は残ります。") }));
    if (run.Status === "pending") await cancelQueued(run.ID);
    else await cancelRun(run.ID);
  }
  async function rewoundFromPicker(text: string, conversationChanged: boolean) {
    setRewindPickerOpen(false);
    if (!selected) return;
    if (!conversationChanged) {
      await reloadConversation(selected.id);
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("Files were restored. The conversation was kept.", "ファイルを戻しました。会話はそのまま残っています。") }));
      return;
    }
    if (draft.trim()) {
      await reloadConversation(selected.id);
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("Rewound. Your current draft was kept instead of the earlier request.", "巻き戻しました。以前の依頼ではなく、現在の下書きを残しています。") }));
      return;
    }
    await rewindToMessage(text);
  }
  async function loadRunDetail(runId: string) {
    return json<RunDetail>(`/runs/${encodeURIComponent(runId)}/detail`);
  }
  function editLatestPrompt(text: string) {
    if (!selected || !text.trim() || sending || attaching) return;
    if (draft.length) {
      setComposerNotices((value) => ({ ...value, [activeDraftKey]: t("Your current draft was kept. Clear it before editing the previous prompt.", "現在の下書きは保持されています。直前の指示を編集する前に下書きを整理してください。") }));
      return;
    }
    setComposerNotices((value) => ({ ...value, [activeDraftKey]: "" }));
    setDrafts((value) => ({ ...value, [activeDraftKey]: text }));
    requestAnimationFrame(() => composerRef.current?.focus());
  }
  async function regenerateLastReply(alreadyRewound = false): Promise<void> {
    if (!selected) throw new Error(t("Open a thread before regenerating.", "再生成するスレッドを開いてください。"));
    if (currentRun) throw new Error(t("Wait for the current run to finish before regenerating.", "再生成する前に、現在の実行の完了を待ってください。"));
    const plan = regeneratePlan(visibleMessages);
    if (!plan) throw new Error(t("There is no reply to regenerate.", "再生成できる回答がありません。"));
    if (plan.targetSeq === null) throw new Error(t("This is the first request, so there is nothing to rewind to.", "これが最初の依頼のため、戻せる位置がありません。"));
    if (!alreadyRewound)
      await json(`/sessions/${encodeURIComponent(selected.id)}/rewind`, "POST", { message: plan.targetSeq, noFiles: true });
    await reloadConversation(selected.id);
    await send(plan.userText);
  }
  async function rewindToMessage(text: string): Promise<void> {
    if (!selected) return;
    await reloadConversation(selected.id);
    setComposerNotices((value) => value[activeDraftKey] ? { ...value, [activeDraftKey]: "" } : value);
    setDrafts((value) => ({ ...value, [activeDraftKey]: text }));
    requestAnimationFrame(() => composerRef.current?.focus());
  }
  function scrollToStatusTarget(target: StatusTarget) {
    const root = document.querySelector<HTMLElement>(".conversation");
    let element: HTMLElement | null = null;
    if (target === "decision") element = root?.querySelector<HTMLElement>(".composer-area .decision-dock") || null;
    else if (target === "run") element = root?.querySelector<HTMLElement>(".messages .run-state") || null;
    else {
      const nodes = root?.querySelectorAll<HTMLElement>(".messages [data-message-seq]");
      element = nodes?.length ? nodes[nodes.length - 1] : null;
    }
    if (!element) return;
    const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    element.scrollIntoView({ block: "center", behavior: reduce ? "auto" : "smooth" });
    const focusable = element.matches("button, [tabindex], a, input, select, textarea")
      ? element
      : element.querySelector<HTMLElement>("button, [tabindex], a, input, select, textarea");
    focusable?.focus({ preventScroll: true });
  }
  function jumpToMessage(seq: number) {
    const element = document.querySelector<HTMLElement>(`.conversation [data-message-seq="${seq}"]`);
    if (!element) {
      setError(t("That message is no longer in this thread.", "そのメッセージはこのスレッドにありません。"));
      return;
    }
    const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    element.scrollIntoView({ block: "center", behavior: reduce ? "auto" : "smooth" });
    element.focus({ preventScroll: true });
  }
  function sendMessageToSession(target: Session) {
    if (!sendTarget) return;
    const block = quotedBlock(selected?.title || t("this thread", "このスレッド"), sendTarget.text);
    const key = draftKey(conn.baseURL, target.id);
    setDrafts((value) => ({ ...value, [key]: value[key]?.trim() ? `${value[key]}\n\n${block}` : block }));
    setSendTarget(null);
    openSession(target.id);
    requestAnimationFrame(() => composerRef.current?.focus());
  }
  function quoteIntoComposer(text: string) {
    if (!text.trim()) return;
    const element = composerRef.current;
    const start = element?.selectionStart ?? draft.length;
    const end = element?.selectionEnd ?? start;
    const result = insertAtCursor(draft, start, end, quoteBlock(text));
    setDrafts((value) => ({ ...value, [activeDraftKey]: result.value }));
    setComposerNotices((value) => value[activeDraftKey] ? { ...value, [activeDraftKey]: "" } : value);
    requestAnimationFrame(() => {
      if (!element) return;
      element.focus();
      element.setSelectionRange(result.caret, result.caret);
    });
  }

  function draftIntoComposer(text: string) {
    if (!text.trim()) return;
    const element = composerRef.current;
    const start = element?.selectionStart ?? draft.length;
    const end = element?.selectionEnd ?? start;
    const result = insertAtCursor(draft, start, end, text);
    setDrafts((value) => ({ ...value, [activeDraftKey]: result.value }));
    setComposerNotices((value) => value[activeDraftKey] ? { ...value, [activeDraftKey]: "" } : value);
    requestAnimationFrame(() => {
      if (!element) return;
      element.focus();
      element.setSelectionRange(result.caret, result.caret);
    });
  }
  async function openForkedSession(newSessionID: string) {
    await refresh();
    openSession(newSessionID, selected?.cwd);
    setComposerNotices((value) => ({ ...value, [draftKey(conn.baseURL, newSessionID)]: t("Branched into a new thread.", "新しいスレッドへ分岐しました。") }));
  }

  async function postApprovalDecision(id: string, action: "allow" | "allow-session" | "allow-always" | "deny") {
    const send = () => json(`/approvals/${encodeURIComponent(id)}/${action}`, "POST", {}, { "Idempotency-Key": `approval-${id}-${action}` }, undefined, approvalOriginRef.current);
    const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
    try {
      await send();
    } catch (first) {
      const unreachable = !(first instanceof APIError) || first.reachable === false;
      if (!unreachable) throw first;
      await wait(600);
      try {
        await send();
      } catch (retry) {

        if (!(retry instanceof APIError) || retry.status !== 409) throw retry;
        for (let attempt = 0; attempt < 4; attempt += 1) {
          const state = await json<Approval>(`/approvals/${encodeURIComponent(id)}`, "GET", undefined, undefined, undefined, approvalOriginRef.current);
          const outcome = approvalDecisionOutcome(state.status, action);
          if (outcome === "applied") return;
          if (outcome === "other") throw retry;
          await wait(500);
        }
        throw retry;
      }
    }
  }

  async function decide(id: string, action: "allow" | "allow-session" | "allow-always" | "deny") {
    if (approvalInFlight.current.has(id)) return;
    approvalInFlight.current.add(id);
    setDecidingApproval(id);
    setUncertainApproval("");
    setUncertainApprovalRecord(null);
    try {
      await postApprovalDecision(id, action);
      await refreshRunState();
    } catch (e) {
      try {
        const state = await json<Approval>(`/approvals/${encodeURIComponent(id)}`, "GET", undefined, undefined, undefined, approvalOriginRef.current);
        if (state.status === "pending") {
          setError(t(`Decision was not applied. The server still shows this approval as pending. ${errorText(e)}`, `決定は適用されていません。サーバーではこの承認はまだ承認待ちです。${errorText(e)}`));
        } else {
          await refreshRunState();
        }
      } catch {
        setUncertainApproval(id);
        setUncertainApprovalRecord(approvals.find((approval) => approval.id === id) || null);
        setError(t(`Approval outcome is unknown. Verify its server state before taking another action. ${errorText(e)}`, `承認の結果を確認できません。次の操作の前にサーバー上の状態を確認してください。${errorText(e)}`));
      }
    } finally {
      approvalInFlight.current.delete(id);
      setDecidingApproval("");
    }
  }
  async function answerQuestion(id: string, answers: string[][]) {
    try {
      await json(`/questions/${encodeURIComponent(id)}/answer`, "POST", { answers });
    } catch (reason) {
      await refreshRunState();
      if (reason instanceof APIError && reason.status === 409) throw new Error(t("This question is no longer waiting for an answer.", "この質問はもう答えを待っていません。"));
      throw reason;
    }
    await refreshRunState();
  }
  async function decideFromHome(id: string, action: "allow" | "allow-session" | "deny") {
    if (approvalInFlight.current.has(id)) throw new Error(t("A decision for this request is already being sent.", "この承認の判断は既に送信中です。"));
    approvalInFlight.current.add(id);
    setDecidingApproval(id);
    try {
      await postApprovalDecision(id, action);
      await refreshRunState();
    } finally {
      approvalInFlight.current.delete(id);
      setDecidingApproval("");
    }
  }
  async function verifyApproval(id: string) {
    setDecidingApproval(id);
    try {
      const state = await json<Approval>(`/approvals/${encodeURIComponent(id)}`, "GET", undefined, undefined, undefined, approvalOriginRef.current);
      if (state.status !== "pending") {
        setUncertainApproval("");
        setUncertainApprovalRecord(null);
        await refreshRunState();
      } else {
        setUncertainApproval("");
        setUncertainApprovalRecord(null);
        setError(t("The server confirms this approval is still pending. Choose Allow once or Deny to decide.", "この承認はまだ保留中です。「今回のみ許可」または「拒否」を選択してください。"));
      }
    } catch (e) {
      setError(t(`Could not verify the approval state. No second decision was sent. ${errorText(e)}`, `承認の状態を確認できませんでした。2回目の決定は送っていません。${errorText(e)}`));
    } finally {
      setDecidingApproval("");
    }
  }
  async function decidePlan(decision: PlanDecision, comment: string) {
    if (activeSessionId === "home") return;
    const sessionID = activeSessionId;
    setPlanBusy(true);
    setPlanError("");
    try {
      const result = await request(`/sessions/${encodeURIComponent(sessionID)}/plan/decision`, "POST", { decision, comment, version: sessionPlan?.version });
      if (activeSessionRef.current === sessionID) setSessionPlan(result.body ? JSON.parse(result.body) as Plan : undefined);
      setWaitingPlans((value) => value.filter((item) => item.session !== sessionID));
      void refreshRunState();
    } catch (reason) {
      const changed = reason instanceof APIError && reason.status === 409 && reason.payload?.code === "plan_changed";
      const message = changed ? t("The plan changed while you were reading it. Check the new version, then decide.", "読んでいる間に計画が変わりました。新しい内容を確かめてから決めてください。") : errorText(reason);
      try {
        const current = await request(`/sessions/${encodeURIComponent(sessionID)}/plan`);
        if (activeSessionRef.current === sessionID) setSessionPlan(current.body ? JSON.parse(current.body) as Plan : undefined);
      } catch (reloadReason) {
        if (reloadReason instanceof APIError && reloadReason.status === 404 && activeSessionRef.current === sessionID) setSessionPlan(undefined);
      }
      if (activeSessionRef.current === sessionID) setPlanError(message);
    } finally {
      setPlanBusy(false);
    }
  }
  function askPlanRevision(comment: string) {
    setMode("plan");
    setDrafts((value) => ({ ...value, [activeDraftKey]: t(`Revise the plan: ${comment}`, `計画を修正してください：${comment}`) }));
  }

  async function stopAndReviseApproval(approval: Approval) {
    if (revisingApproval.current) return;
    revisingApproval.current = true;
    try {
      await json(`/runs/${encodeURIComponent(approval.run_id)}/cancel`, "POST", {});
    } catch (e) {
      setError(t(`Stopping the run failed. ${errorText(e)}`, `実行を停止できませんでした。${errorText(e)}`));
      return;
    } finally {
      revisingApproval.current = false;
      void refreshRunState();
    }
    setDrafts((value) => (value[activeDraftKey] || "").trim() ? value : { ...value, [activeDraftKey]: t(`Do not run ${approval.tool} again. Instead: `, `${approval.tool} はもう実行しないでください。代わりに：`) });
    requestAnimationFrame(() => composerRef.current?.focus());
  }
  function switchPlanToBuild() {
    setMode("build");
    setDrafts((value) => {
      const current = value[activeDraftKey] || "";
      return current.trim() ? value : { ...value, [activeDraftKey]: t("Carry out the approved plan.", "承認された計画を実行してください。") };
    });
  }
  // Beside the list while the sidebar is open, otherwise above the page: the narrow rail has no room for a question.
  const asideNotices = trashingRunning || removingProject || putAway ? <>
    {trashingRunning && <ConfirmAction
      key={trashingRunning.id}
      className="is-sidebar"
      message={t(`"${trashingRunning.title || "Untitled thread"}" is running. Stop the run and move the thread to the trash?`, `「${trashingRunning.title || "無題のスレッド"}」は実行中です。実行を止めて、ゴミ箱へ移しますか？`)}
      confirmLabel={t("Stop and move to trash", "止めてゴミ箱へ移す")}
      busy={trashBusy}
      onConfirm={() => void trashSession(trashingRunning, true)}
      onCancel={() => setTrashingRunning(null)}
    />}
    {removingProject && <ConfirmAction
      key={removingProject.path}
      className="is-sidebar"
      message={t(`Remove "${projectDisplayName(removingProject)}" from the project list? Its folder and threads are not deleted.`, `「${projectDisplayName(removingProject)}」を一覧から外しますか？フォルダとスレッドは消えません。`)}
      confirmLabel={t("Remove from list", "一覧から外す")}
      busy={removingProjectBusy}
      onConfirm={() => void confirmRemoveProject(removingProject)}
      onCancel={() => setRemovingProject(null)}
    />}
    {putAway && <p className="sidebar-undo" role="status"><span>{putAway.to === "trash"
      ? t(`"${putAway.session.title || "Untitled thread"}" is in the trash.`, `「${putAway.session.title || "無題のスレッド"}」をゴミ箱へ移しました。`)
      : t(`"${putAway.session.title || "Untitled thread"}" is archived.`, `「${putAway.session.title || "無題のスレッド"}」をアーカイブしました。`)}</span>
      <button type="button" className="secondary" onClick={() => void undoPutAway(putAway)}>{t("Undo", "元に戻す")}</button></p>}
  </> : null;
  const activeProject = activeTab?.kind === "project" ? projects.find((project) => project.path === activeTab.path) : undefined;
  const activeProjectHeader = activeTab?.kind === "project" ? <header className="nh-project-head">
    <div><h1>{activeProject?.name || activeTab.path.split(/[\\/]/).at(-1)}</h1><p title={activeTab.path}>{activeTab.path}</p></div>
    <div className="nh-project-actions"><button type="button" className="primary" onClick={() => { createNewSection(); }}>{t("New thread in this project", "このプロジェクトで新しいスレッド")}</button>
    {activeProject && <HomeProjectActions project={activeProject} disabled={apiState === "offline" || apiState === "checking"} canRemove onSetFavorite={setProjectFavorite} onRemove={removeProject} />}</div>
  </header> : undefined;
  const sideSessions = sessions.filter(
    (s) =>
      !s.archived &&
      (s.title + s.cwd).toLowerCase().includes(search.toLowerCase()),
  );
  const projectAt = (path: string) => projects.find((project) => sameDirectory(project.path, path));
  const folderProject = selected ? projectAt(resolveSessionProject(selected.cwd, "", projects)) : undefined;
  const folderProjectName = folderProject ? projectDisplayName(folderProject) : "";
  const sessionApprovals = approvals.filter((a) => a.session === activeSessionId);
  const sessionQuestions = questions.filter((question) => question.session === activeSessionId);

  const detailsPlace = detailsPlacement(prefs.details.place, windowShape.height);
  // Beside the chat the details already say these; behind an overlay they do not count as shown.
  const detailsSay = (id: "goal" | "checklist") => workPaneBeside && workspaceVisible && detailsFront && prefs.details.items.includes(id);
  const decisionWaiting = sessionPlan?.status === "awaiting_approval" || sessionApprovals.length > 0 || sessionQuestions.length > 0;
  if (uncertainApprovalRecord?.session === activeSessionId && !sessionApprovals.some((a) => a.id === uncertainApprovalRecord.id)) {
    sessionApprovals.push(uncertainApprovalRecord);
  }

  function openObjectMenu(element: Element | null, x?: number): boolean {
    const found = menuTargetOf(element);
    if (!found) return false;
    if (!objectMenuContent(found.target)) return false;
    const { left, right, top, bottom } = found.node.getBoundingClientRect();
    const from = element?.closest<HTMLElement>("button, summary, a") ?? found.node.querySelector<HTMLElement>("button, summary, a") ?? found.node;
    setObjectMenu({ target: found.target, at: { x: x === undefined ? left : Math.max(left, Math.min(x, right)), top, bottom }, from });
    return true;
  }
  // One listener on the window, after every part's own handler: a right click or the menu key on a thread, project or tab.
  const openMenuFor = useRef(openObjectMenu);
  openMenuFor.current = openObjectMenu;
  useEffect(() => {
    const click = (event: MouseEvent) => { if (!event.defaultPrevented && openMenuFor.current(event.target as Element, event.clientX)) event.preventDefault(); };
    const key = (event: KeyboardEvent) => { if ((event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")) && !event.defaultPrevented && openMenuFor.current(event.target as Element)) event.preventDefault(); };
    window.addEventListener("contextmenu", click);
    window.addEventListener("keydown", key);
    return () => { window.removeEventListener("contextmenu", click); window.removeEventListener("keydown", key); };
  }, []);
  /** The same actions for a thread wherever it is shown. */
  function threadItems(session: Session): MenuItem[] {
    const run = latestActiveRun(runs, session.id);
    return threadMenuItems(session, { showing: activeSessionId === session.id, running: !!run, temporary: isTemporaryWorkspace(session.cwd) }, {
      open: () => openSession(session.id, session.cwd),
      rename: () => { setSessionRenameError(""); setNaming({ kind: "thread", session }); },
      pin: () => void togglePinned(session),
      move: () => openPromote(session),
      stop: () => { if (run) void (run.Status === "pending" ? cancelQueued(run.ID) : cancelRun(run.ID)); },
      archive: () => void setArchived(session, true),
      trash: () => void trashSession(session),
    }, t);
  }
  function projectItems(project: Project): MenuItem[] {
    return projectMenuItems(project, { showing: activeTab?.kind === "project" && sameDirectory(activeTab.path, project.path), offline: apiState === "offline" || apiState === "checking" }, {
      open: () => { openProject(project.path); },
      newThread: () => { createNewSection("", project.path); },
      favorite: () => void setProjectFavorite(project.path, !project.favorite).catch((reason) => setError(errorText(reason))),
      rename: () => { setSessionRenameError(""); setNaming({ kind: "project", project }); },
      remove: () => setRemovingProject(project),
    }, t);
  }
  function objectMenuContent({ threadID, projectPath, tabID }: MenuTarget): { heading: string; items: MenuItem[] } | null {
    const tab = tabID ? prefs.appTabs.find((item) => item.id === tabID) : undefined;
    const session = threadID ? sessions.find((item) => item.id === threadID) : undefined;
    const project = projectPath ? projectAt(projectPath) : undefined;
    const tabItems = tab ? tabMenuItems({
      group: () => setNaming({ kind: "tab", tabID: tab.id, groupID: tab.groupId || "" }),
      close: tab.kind === "home" || sendingNewSectionId === tab.id ? undefined : () => void closeTab(tab.id),
    }, t) : [];
    const items = withTabItems(session ? threadItems(session) : project ? projectItems(project) : [], tabItems);
    if (!items.length) return null;
    return { heading: session ? session.title || t("Untitled thread", "無題のスレッド") : project ? projectDisplayName(project) : tab ? tabTitle(tab) : "", items };
  }
  function tabTitle(tab: (typeof prefs.appTabs)[number]): string {
    if (tab.kind === "home") return t("Home", "ホーム");
    if (tab.kind === "search") return t("Search", "検索");
    if (tab.kind === "new") return t("New thread", "新しいスレッド");
    if (tab.kind === "project") return projects.find((project) => project.path === tab.path)?.name || tab.path.split(/[\\/]/).at(-1) || tab.path;
    return sessions.find((session) => session.id === tab.sessionId)?.title || t("Thread", "スレッド");
  }

  async function readNotice(notice: Notice) {
    try {
      if (!notice.read_at) await json(`/notifications/${notice.id}/read`, "POST", {});
      if (notice.session) openSession(notice.session);
      await refresh();
    } catch (e) {
      setError(errorText(e));
    }
  }

  async function resolveNotice(id: string) {
    await json(`/notifications/${encodeURIComponent(id)}/resolve`, "POST", {}, { "Idempotency-Key": `notice-resolve-${id}` });
    await refreshNotifications();
  }

  async function readAllNotifications() {
    try {
      await json("/notifications/read-all", "POST", {});
      await refresh();
    } catch (e) {
      setError(errorText(e));
    }
  }

  async function correlateNotices(source: Notice, target: Notice): Promise<boolean> {
    try {
      await json(`/notifications/${source.id}/correlate`, "POST", { with_id: target.id });
      await refresh();
      return true;
    } catch (e) {
      setError(errorText(e));
      return false;
    }
  }

  async function unlinkNoticeCorrelation(notice: Notice): Promise<boolean> {
    try {
      await json(`/notifications/${notice.id}/correlate`, "DELETE");
      await refresh();
      return true;
    } catch (e) {
      setError(errorText(e));
      return false;
    }
  }

  const activeRunCount = runs.filter((run) => activeStatus(run.Status)).length;
  const closeBehavior = useCloseBehavior(activeRunCount);

  const windowControls = chrome !== "mac" && chrome !== "linux" && typeof window !== "undefined" ? window.wails?.Window : undefined;
  return (
    <>
    {closeBehavior.confirmOpen && <QuitConfirmBanner activeRuns={activeRunCount} onQuit={closeBehavior.confirmQuit} onCancel={closeBehavior.cancelQuit} />}
    <div className="app-shell" data-shape={windowShape.shape} data-nav={windowShape.navigation} data-narrow={windowShape.narrow ? "" : undefined} data-short={windowShape.short ? "" : undefined}>

    <a className="skip-link" href="#main-content" onClick={(event) => { event.preventDefault(); document.getElementById("main-content")?.focus(); }}>{t("Skip to main content", "メインの内容へ移動")}</a>
    <header className="titlebar" aria-label="CreateCode window controls">
      <button className="icon titlebar-sidebar-toggle" aria-label={compactViewport ? (mobileNavigationOpen ? t("Close navigation menu", "ナビゲーションメニューを閉じる") : t("Open navigation menu", "ナビゲーションメニューを開く")) : (sidebarOpen ? t("Collapse sidebar", "サイドバーを折りたたむ") : t("Expand sidebar", "サイドバーを開く"))} title={compactViewport ? (mobileNavigationOpen ? t("Close navigation menu", "ナビゲーションメニューを閉じる") : t("Open navigation menu", "ナビゲーションメニューを開く")) : (sidebarOpen ? t("Collapse sidebar", "サイドバーを折りたたむ") : t("Expand sidebar", "サイドバーを開く"))} onClick={() => setSidebarOpen(!sidebarOpen)}>
        {compactViewport ? (mobileNavigationOpen ? <X size={17}/> : <Menu size={17}/>) : (sidebarOpen ? <PanelLeftClose size={17}/> : <PanelLeftOpen size={17}/>)}
      </button>
      <strong className="titlebar-brand">CreateCode</strong>
      <NotificationsPopover notices={notices} onReadNotice={readNotice} onReadAll={readAllNotifications} onCorrelate={correlateNotices} onUnlink={unlinkNoticeCorrelation} threadTitle={(id) => sessions.find((item) => item.id === id)?.title || undefined} waitingFor={(id) => { const counts = waitingIn(id, stateSources); return waitingTotal(counts) ? waitingLabel(counts, t) : ""; }} />
      {!sidebarOpen && waitingTotal(waitingEverywhere) > 0 && <button type="button" className="titlebar-waiting" aria-label={t(`${waitingEverywhereLabel}. Open the oldest`, `${waitingEverywhereLabel}。一番古いものを開く`)} title={waitingEverywhereLabel}
        onClick={() => { const oldest = waitingEntries(stateSources).at(-1); if (oldest) openSession(oldest.session); }}><Hand size={15} aria-hidden="true" /><span>{waitingTotal(waitingEverywhere)}</span></button>}

      {windowShape.navigation === "overlay" && windowShape.narrow && windowShape.shape === "tall" && !sidebarOpen && <div className="titlebar-connection">
        <ConnectionStatus
          connected={conn.connected}
          api={apiState}
          stream={stream}
          resyncing={resyncing}
          reconnecting={canAutoReconnect && !conn.connected && conn.errorCode === "server_unavailable"}
          busy={serverBusyActive}
        />
      </div>}
      <div className="titlebar-drag-space" aria-hidden="true" />
      {activeTab?.kind !== "home" && <button className="icon workspace-toggle" aria-label={workspaceVisible ? t("Hide workspace", "作業パネルを閉じる") : t("Show workspace", "作業パネルを開く")} title={workspaceVisible ? t("Hide workspace", "作業パネルを閉じる") : t("Show workspace", "作業パネルを開く")} onClick={() => setWorkspaceOpen(!workspaceVisible)}>{workspaceVisible ? <PanelRightClose size={17}/> : <PanelRightOpen size={17}/>}</button>}
      {windowControls && <div className="window-controls" aria-label={t("Window controls","ウィンドウ操作")}>
        <button className="icon" aria-label={t("Minimize window","最小化")} title={t("Minimize","最小化")} disabled={!windowControls} onClick={() => void windowControls?.Minimise()}><Minus size={15}/></button>
        <button className="icon" aria-label={t("Maximize or restore window","最大化または元に戻す")} title={t("Maximize or restore","最大化または元に戻す")} disabled={!windowControls} onClick={() => void windowControls?.ToggleMaximise()}><Square size={12}/></button>
        <button className="icon window-close" aria-label={t("Close window","ウィンドウを閉じる")} title={t("Close","閉じる")} disabled={!windowControls} onClick={() => void windowControls?.Close()}><X size={15}/></button>
      </div>}
    </header>
    <div
      className={`app ${sidebarOpen ? "" : "rail"} ${workspaceVisible && workPaneBeside ? "" : "no-workspace"} ${workPaneBeside ? "" : "work-overlay"} ${workspaceVisible && !workPaneBeside ? "work-overlay-open" : ""} ${compactViewport && sidebarOpen ? "mobile-navigation-open" : ""}`}
      style={
        {
          "--workspace-width": prefs.workspaceWidth + "px",
        } as React.CSSProperties
      }
    >
      <aside className="sidebar" aria-label={t("Navigation", "ナビゲーション")}>
        <nav>
          <button
            aria-label={t("Home","ホーム")}
            title={t("Home","ホーム")}
            className={activeTab?.kind === "home" ? "nav active" : "nav"}
            onClick={() => activateTab("home")}
          >
            <Home size={17} />
            <span>{t("Home", "ホーム")}</span>
          </button>
        </nav>
        {!sidebarOpen ? <div className="sidebar-search-rail"><button className="nav" aria-label={t("Search all work", "すべての作業を検索")} title={t("Search all work", "すべての作業を検索")} onClick={() => openSearch(search)}><Search size={17}/></button></div> : <div className="sidebar-search">
          <div className="sidebar-search-row"><button className="icon search-filter-toggle" aria-label={t("Search filters","検索条件")} title={t("Search filters","検索条件")} aria-expanded={searchFilterOpen} onClick={() => setSearchFilterOpen((value) => !value)}><Filter size={14}/></button><label className="search"><Search size={15}/><input aria-label={t("Search all work", "すべての作業を検索")} placeholder={t("Search","検索")} value={search} onChange={(event) => setSearch(event.target.value)} onKeyDown={(event) => { if (event.key === "Enter" && !event.nativeEvent.isComposing) openSearch(search); }}/></label></div>
          {searchFilterOpen && <div className="sidebar-search-filters"><select aria-label={t("Search scope","検索範囲")} value={searchFilters.scope} onChange={(event) => setSearchFilters((value) => ({ ...value, scope: event.target.value }))}><option value="all">{t("All projects", "すべてのプロジェクト")}</option><option value="project">{t("Current project", "現在のプロジェクト")}</option><option value="session">{t("Current thread", "現在のスレッド")}</option></select><select aria-label={t("Search type","検索対象")} value={searchFilters.kind} onChange={(event) => setSearchFilters((value) => ({ ...value, kind: event.target.value }))}><option value="all">{t("All types", "すべての種類")}</option><option value="message">{t("Messages", "メッセージ")}</option><option value="log">{t("Logs", "ログ")}</option><option value="session">{t("Threads", "スレッド")}</option></select><select aria-label={t("Search period","検索期間")} value={searchFilters.period} onChange={(event) => setSearchFilters((value) => ({ ...value, period: event.target.value }))}><option value="all">{t("Any time", "すべての期間")}</option><option value="24h">{t("Past 24 hours", "過去24時間")}</option><option value="7d">{t("Past 7 days", "過去7日間")}</option><option value="30d">{t("Past 30 days", "過去30日間")}</option></select></div>}
        </div>}
        <div className="sidebar-body">
          <div className="sidebar-navigation-content">
          <div className="section-label">{t("WORKSPACE", "ワークスペース")}</div>
          <button className="nav" onClick={() => { createNewSection(); }} aria-label={t("Create new thread", "新しいスレッドを作成")} title={t("New thread", "新しいスレッド")}><Plus size={16}/><span>{t("New thread", "新しいスレッド")}</span></button>
          <select
            aria-label={t("Project scope", "プロジェクトの範囲")}
            value={scope}
            onChange={(e) =>
              e.target.value ? openProject(e.target.value) : activateTab("home")
            }
          >
            <option value="">{t("All projects", "すべてのプロジェクト")}</option>
            {projects.map((project) => (

              <option key={project.path} value={project.path} title={project.path}>
                {projectDisplayName(project)}
              </option>
            ))}
          </select>
          <div className="section-label section-label--with-count">
            <span className="section-label-text"><span className="section-label-word">{t("THREADS", "スレッド")}</span> <span className="section-label-count">{sideSessions.length}</span></span>
          </div>
          {groupingError && <p className="sidebar-empty" role="status">{t("Some project links are unavailable. Threads use their working folder until links load.", "一部のプロジェクト関連付けを取得できません。読み込まれるまでスレッドを作業フォルダにまとめます。")}</p>}
          <SidebarSessions sessions={sideSessions} projects={search ? projects.filter((project) => sideSessions.some((session) => (sessionProjects[session.id] || session.cwd) === project.path)) : projects} associations={sessionProjects} runs={runs} notices={notices} approvals={approvals} questions={questions} plans={plansWaiting} activeSessionID={activeSessionId} onOpenSession={openSession} onOpenProject={openProject} onPin={(session) => void togglePinned(session)} onTrash={(session) => void trashSession(session)} />
          {conn.connected && !sideSessions.length && (search || !projects.length) && (
            <p className="sidebar-empty">{search ? t("No matching threads.", "一致するスレッドはありません。") : t("Your threads will appear here.", "スレッドがここに表示されます。")}</p>
          )}
          </div>
        </div>
        {sidebarOpen && asideNotices}
        <div className="sidebar-foot">
          <button
            className="nav"
            aria-keyshortcuts={inputPlatform === "mac" ? "Meta+Comma" : "Control+Comma"}
            onClick={() => { setSettingsCategory("Connection"); setSettings(true); }}
          >
            <Settings size={17} aria-hidden="true" />
            <span>{t("Settings", "設定")}</span>
            <kbd aria-hidden="true">{shortcutLabel("Mod+,", inputPlatform)}</kbd>
          </button>
          <ConnectionStatus
            connected={conn.connected}
            api={apiState}
            stream={stream}
            resyncing={resyncing}
            reconnecting={canAutoReconnect && !conn.connected && conn.errorCode === "server_unavailable"}
            busy={serverBusyActive}
          />
        </div>
      </aside>
      {compactViewport && sidebarOpen && <button className="mobile-sidebar-scrim" aria-label={t("Close navigation menu", "ナビゲーションメニューを閉じる")} onClick={() => setMobileNavigationOpen(false)} />}
      {workspaceVisible && !workPaneBeside && <button type="button" className="work-overlay-scrim" tabIndex={-1} aria-label={t("Close workspace", "作業パネルを閉じる")} onClick={() => setWorkOverlayOpen(false)} />}
      <main className="main" id="main-content" tabIndex={-1}>
        <div className="tabbar">
          <div className="app-tabs" ref={tabStrip}>

            <div
              role="tablist"
              aria-label={t("Open workspaces", "開いている作業")}
              aria-owns={prefs.appTabs.length ? prefs.appTabs.map((_, index) => `app-tab-${index}`).join(" ") : undefined}
              style={{ display: "contents" }}
            />
            {prefs.appTabs.map((tab, index) => {
              const title = tabTitle(tab);
              const tabStatus = tab.kind === "session" ? sessionStatus(tab.sessionId, stateSources) : null;
              const tabStatusLabel = tabStatus && tabStatus.status !== "idle" ? sessionStatusLabel(tabStatus.status, tabStatus.waiting, t) : "";
              const accessibleTitle = sessionStatusTabTitle(title, tabStatus, t);
              return (
                <div role="presentation" draggable className={`app-tab ${tab.kind === "home" || tab.kind === "search" ? "app-tab--fixed" : ""} ${activeTab?.id === tab.id ? "selected" : ""} ${tab.groupId ? "grouped" : ""}`} key={tab.id} data-tab={tab.id} data-thread-id={tab.kind === "session" ? tab.sessionId : undefined} data-project-path={tab.kind === "project" ? tab.path : undefined} onDragStart={(event) => event.dataTransfer.setData("text/tab-id", tab.id)} onDragOver={(event) => event.preventDefault()} onDrop={(event) => { event.preventDefault(); setPrefs((value) => reorderAppTab(value, event.dataTransfer.getData("text/tab-id"), tab.id)); }}>
                  <button
                    role="tab"
                    id={`app-tab-${index}`}
                    data-tab-id={tab.id}
                    aria-selected={activeTab?.id === tab.id}
                    tabIndex={activeTab?.id === tab.id ? 0 : -1}
                    title={tab.groupId ? `${accessibleTitle}\n${t("Group", "グループ")}: ${tab.groupId}` : accessibleTitle}
                    onClick={() => activateTab(tab.id)}
                    onKeyDown={(event) => {
                      const delta = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
                      if (delta) {
                        event.preventDefault();
                        const next = prefs.appTabs[(index + delta + prefs.appTabs.length) % prefs.appTabs.length];
                        activateTab(next.id);
                        event.currentTarget.parentElement?.parentElement?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[((index + delta + prefs.appTabs.length) % prefs.appTabs.length)]?.focus();
                      } else if (event.key === "Delete" && tab.kind !== "home") {
                        event.preventDefault();
                        void closeTab(tab.id);
                      }
                    }}
                  >
                    {tab.kind === "home" ? <Home size={15} /> : tab.kind === "search" ? <Search size={15}/> : tab.kind === "new" ? null : tab.kind === "project" ? <Folder size={15} /> : <SessionStatusIcon status={tabStatus?.status || "idle"} waiting={tabStatus?.waiting} decorative />}
                    <span>{title}</span>
                    {tabStatusLabel && <span className="sr-only"> — {tabStatusLabel}</span>}
                  </button>
                  {tab.kind !== "home" && (
                    <button className="icon" aria-label={t(`Close ${title} tab`, `${title}のタブを閉じる`)} title={t(`Close ${title} tab`, `${title}のタブを閉じる`)} disabled={sendingNewSectionId === tab.id} onClick={() => void closeTab(tab.id)}>
                      <X size={12} />
                    </button>
                  )}
                </div>
              );
            })}
            <button className="icon tab-add" aria-label={t("Create new thread", "新しいスレッドを作成")} title={t("New thread", "新しいスレッド")} onClick={() => { createNewSection(); }}><Plus size={17}/></button>
          </div>
        </div>
        {!sidebarOpen && asideNotices && <div className="main-notices">{asideNotices}</div>}
        {error && (
          <div className="error-banner" role="alert">
            <span>{error}</span>
            <button className="text-button" onClick={() => void (desktopBridgeState === "unavailable" ? probeDesktopConnection(true) : refresh())}>
              {desktopBridgeState === "unavailable" ? t("Retry desktop connection", "デスクトップ接続を再試行") : t("Retry", "再試行")}
            </button>
            <button
              className="icon"
              aria-label={t("Dismiss error", "エラーを閉じる")}
              onClick={() => setError("")}
            >
              <X size={14} />
            </button>
          </div>
        )}
        {serverBusy && conn.connected && (

          <div className="server-busy-banner" role="status">
            <span>{serverBusyText(serverBusy.status, busySecondsLeft(serverBusy.retryAt, busyClock), t)}</span>
            <button className="text-button" onClick={retryBusyNow}>{t("Retry now", "今すぐ再試行")}</button>
          </div>
        )}
        <Suspense fallback={<div className="view-loading" role="status">{t("Loading view…", "画面を読み込み中…")}</div>}>
        {activeTab?.kind === "search" ? (
          <SearchView
            key={`${conn.baseURL}:search`}
            initialQuery={search}
            initialScope={activeSearchTarget?.scope || "all"}
            initialKind={searchFilters.kind}
            initialPeriod={searchFilters.period}
            sessions={sessions}
            projects={projects}
            currentSessionId={activeSearchTarget?.sessionId}
            currentProjectPath={activeSearchTarget?.projectPath}
            notice={activeSearchTarget?.notice}
            scopeRequest={searchScopeRequest}
            statusOf={(id) => sessionStatus(id, stateSources)}
            onClose={closeSearch}
            onOpenHit={async (hit: SearchHit, term: string) => {
              if (hit.kind === "project") {
                if (hit.projectPath && projects.some((project) => project.path === hit.projectPath)) { setSearchOpen(false); openProject(hit.projectPath); }
                else setError(t("This project search result is no longer available. No other project was opened.", "この検索結果のプロジェクトは利用できません。別のプロジェクトは開いていません。"));
                return;
              }
              if (!hit.sessionId || !sessions.some((session) => session.id === hit.sessionId)) { setError(t("This thread search result is no longer available. No other thread was opened.", "この検索結果のスレッドは利用できません。別のスレッドは開いていません。")); return; }
              const exactEvent = hit.kind === "log" && Number.isSafeInteger(hit.eventId);
              const exactIntent = hit.kind === "log" && !!hit.intentId && !!hit.runId;
              if ((hit.kind === "message" && (!Number.isSafeInteger(hit.seq) || hit.seq! < 0)) || (hit.kind === "log" && !exactEvent && !exactIntent)) {
                setError(t("The server did not provide an exact location for this result. No other item was opened.", "この検索結果の正確な場所がサーバーから提供されませんでした。別の項目は開いていません。")); return;
              }
              if (exactEvent && hit.eventId !== undefined) {
                try {
                  const exact = await loadExactEvent(hit.sessionId!, hit.eventId, (since, limit) => json<{ items: EventRow[] | null }>("/events/history" + query({ session: hit.sessionId!, since: String(since), limit: String(limit) })));
                  if (!exact) { setError(t("The original search log is no longer available. No neighboring event was opened.", "検索対象のログは利用できません。別のイベントは開いていません。")); return; }
                  setEvents((current) => mergeSessionEvents(current, [exact], hit.sessionId!));
                } catch (reason) {
                  setError(`${t("The log entry of this search result could not be found, so nothing was opened.", "この検索結果のログを確認できなかったため、何も開いていません。")} ${errorText(reason)}`); return;
                }
              }
              setConversationTarget(hit.kind === "message" ? { sessionId: hit.sessionId, seq: hit.seq, snippet: hit.snippet, term }
                : exactEvent ? { sessionId: hit.sessionId, eventId: hit.eventId, snippet: hit.snippet, term }
                  : exactIntent ? { sessionId: hit.sessionId, intentId: hit.intentId, runId: hit.runId, tool: hit.tool, actor: hit.actor, outcome: hit.outcome, updatedAt: hit.updatedAt, snippet: hit.snippet, term }
                    : null);
              setSearchOpen(false); openSession(hit.sessionId);
            }}
          />
        ) : activeTab?.kind === "new" ? (
          <div className="new-section-view">
            <div className="new-section-card">
              <div className="new-section-intro">
                <p className="breadcrumb">{t("New thread", "新しいスレッド")}</p>
                <h1>{t("What would you like to work on?", "何に取り組みたいですか？")}</h1>
                {activeNewDraft?.cwd ? <p className="new-section-project-context">{t("This conversation will use the selected project folder:", "このスレッドでは選択中のプロジェクトフォルダを使います：")} <code title={activeNewDraft.cwd}>{activeNewDraft.cwd}</code></p> : <p>{t("A private workspace is created when you send. You can choose a project later.", "送信時に作業スペースを作成します。プロジェクトは後から選べます。")}</p>}
              </div>
              {!conn.connected && <p role={apiState === "auth-error" || desktopBridgeState === "unavailable" ? "alert" : "status"} className={apiState === "auth-error" || desktopBridgeState === "unavailable" ? "field-error" : "recovery-checking"}>{desktopBridgeState === "checking" ? "Checking server connection…" : desktopBridgeState === "unavailable" ? t("The local CreateCode browser bridge is unavailable. Start the desktop app or browser verification host, then retry.", "CreateCodeのローカル接続ブリッジに接続できません。デスクトップアプリまたはブラウザー検証ホストを起動して、再試行してください。") : apiState === "auth-error" ? t("Authentication failed. Check your server token, then reconnect.", "認証に失敗しました。サーバートークンを確認して再接続してください。") : canAutoReconnect && conn.errorCode === "server_unavailable" ? t("Reconnecting to the configured server. You can open Connection settings to change it.", "設定済みサーバーへ再接続しています。接続設定から接続先を変更できます。") : t("Connect to your server to check secure draft recovery. Sending stays disabled until you connect.", "安全な下書きの復旧にはサーバーへの接続が必要です。接続するまで送信できません。")}</p>}
              {!conn.connected && desktopBridgeState === "unavailable" && <button className="secondary" onClick={() => void probeDesktopConnection(true)}>{t("Retry desktop connection", "デスクトップ接続を再試行")}</button>}
              {!conn.connected && desktopBridgeState === "available" && !canAutoReconnect && <button className="secondary" onClick={() => { setSettingsCategory("Connection"); setSettings(true); }}>{t("Open connection settings", "接続設定を開く")}</button>}
              {conn.connected && newSectionRecoveryState === "checking" && <p role="status" className="recovery-checking">{t("Checking encrypted draft recovery…", "下書きの安全な復元を確認しています…")}</p>}
              {conn.connected && newSectionRecoveryState === "unavailable" && <div role="alert" className="field-error"><p>{t("Sending is disabled because secure draft recovery is unavailable. Restart the app and try again.", "下書きの安全な復元を利用できないため、送信できません。アプリを再起動してもう一度お試しください。")}</p>{newSectionRecoveryError && <details><summary>{t("Details", "詳細")}</summary><p>{newSectionRecoveryError}</p></details>}</div>}
              {newSectionRecoveries[activeTab.sectionId]?.record.warning && <div role="alert" className="field-error"><p>{recoveryWarningText(newSectionRecoveries[activeTab.sectionId].record.warning!, t)}</p>{newSectionRecoveries[activeTab.sectionId].record.diagnostics?.length ? <button className="secondary" onClick={() => void navigator.clipboard.writeText(JSON.stringify({ version: 1, diagnostics: newSectionRecoveries[activeTab.sectionId].record.diagnostics }, null, 2)).catch((error: unknown) => setError(errorText(error)))}>{t("Copy diagnostic details", "診断情報をコピー")}</button> : null}</div>}
              {newSectionRecoveryConflicts[activeTab.sectionId] && <p role="alert" className="field-error">{recoveryWarningText(newSectionRecoveryConflicts[activeTab.sectionId], t)}</p>}
              {agentLoadError && <p role="status" className="recovery-checking">Agent profiles are unavailable. {agentLoadError}</p>}
              {activeNewDraft?.files.trim() && (!activeNewDraft.cwd.trim() || newSectionAttachmentPaths(activeNewDraft.files).some((path) => !isSafeNewSectionAttachmentPath(path))) && <div role="alert" className="field-error"><p>{t("These saved file references need a project folder and must stay inside it. Select the original project or remove the references before sending.", "保存されたファイル参照にはプロジェクトフォルダが必要で、その中に置く必要があります。元のプロジェクトを選ぶか、送信前に参照を削除してください。")}</p><button className="secondary" disabled={sending || newSectionRecoveryState !== "ready"} onClick={() => setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft!, files: "" } }))}>{t("Remove files", "ファイルを削除")}</button></div>}
              <div
                className={`new-section-composer${newSectionDropActive ? " is-drop-target" : ""}`}
                onDragEnter={handleNewSectionComposerDragEnter}
                onDragOver={handleNewSectionComposerDragOver}
                onDragLeave={handleNewSectionComposerDragLeave}
                onDrop={handleNewSectionComposerDrop}
              >
                {newSectionDropActive && <p className="composer-drop-hint" role="status">{t("Drop files to attach", "ドロップして添付")}</p>}
                <input ref={newSectionFileInputRef} className="composer-file-input" type="file" multiple accept="image/png,image/jpeg,image/webp,image/gif,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,application/vnd.openxmlformats-officedocument.presentationml.presentation,video/mp4,video/webm,.docx,.xlsx,.pptx,.mp4,.webm,text/*,.txt,.md,.markdown,.json,.jsonc,.yaml,.yml,.toml,.xml,.html,.css,.js,.jsx,.ts,.tsx,.go,.rs,.py,.java,.cs,.c,.h,.cpp,.sh,.ps1,.sql,.csv" tabIndex={-1} aria-hidden="true" aria-label={t("Choose files for the first message", "最初のメッセージに添付するファイルを選択")} onChange={(event) => { const files = Array.from(event.currentTarget.files || []); event.currentTarget.value = ""; void attachBrowserFilesToNewSection(files); }} />
                {(activeNewDraft?.attachments || []).length > 0 && <div className="new-section-uploaded-attachments" aria-label={t("Local files attached", "添付したローカルファイル")}>
                  {(activeNewDraft?.attachments || []).map((attachment) => <span className="composer-attachment-chip" key={attachment.id} title={attachment.name}>{attachment.kind === "image" ? <img src={`data:${attachment.mediaType};base64,${attachment.data}`} alt={attachment.name} /> : <FileCode2 size={12} />}<span>{attachment.name}</span><button type="button" aria-label={t(`Remove ${attachment.name}`, `${attachment.name}を削除`)} disabled={sending || attaching || newSectionRecoveryState !== "ready"} onClick={() => setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft!, attachments: (activeNewDraft!.attachments || []).filter((item) => item.id !== attachment.id) } }))}><X size={12}/></button></span>)}
                </div>}
                {activeNewDraft && !activeNewDraft.text.trim() && (activeNewDraft.attachments || []).length === 0 && newSectionAttachmentPaths(activeNewDraft.files || "").length === 0 && (
                  <p className="first-attach-hint">
                    <button type="button" disabled={sending || attaching || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]} onClick={() => newSectionFileInputRef.current?.click()}>
                      <Paperclip size={12} aria-hidden="true" />{t("Attach files", "ファイルを添付")}
                    </button>
                    <span>{t("or drop or paste them here. They are sent with your first message.", "ここへのドロップや貼り付けでも添付できます。最初のメッセージと一緒に送信されます。")}</span>
                  </p>
                )}
                {newSectionImageModelWarning && <p className="composer-connection" role="status">{newSectionImageModelWarning}</p>}
                {newSectionAttachmentPaths(activeNewDraft?.files || "").length > 0 && <div className="composer-attachment-chips" aria-label={t("Project files attached", "添付したプロジェクトファイル")}>
                  {newSectionAttachmentPaths(activeNewDraft?.files || "").map((path) => <span className="composer-attachment-chip" key={path}><span title={path}>{path}</span><button type="button" aria-label={t(`Remove ${path}`, `${path}を削除`)} disabled={sending || newSectionRecoveryState !== "ready"} onClick={() => setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft!, files: encodeNewSectionAttachmentPaths(newSectionAttachmentPaths(activeNewDraft!.files).filter((item) => item !== path)) } }))}><X size={12}/></button></span>)}
                </div>}
                {newSectionImageModelUnsupported && <p className="composer-connection" role="status">{t("The selected model cannot read images. Choose a model marked Vision; your files will stay attached.", "選択中のモデルは画像を読めません。Vision対応モデルを選んでください。添付ファイルは保持されます。")}</p>}
                {newSectionNotices[activeTab.sectionId] && <p className="composer-connection" role="status">{newSectionNotices[activeTab.sectionId]}</p>}
                {newSectionAssist.listbox}
                {newSectionAssist.chips}
                {activeNewDraft && newSectionGoalOpenVisible && <GoalPlanFields collapsible={false} value={newSectionGoalPlan} disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]} onChange={(plan) => setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft, ...plan } }))} />}
                {newTaskModelOverridden && !newTaskAgentModelBlocked && <p className="composer-connection" role="status">{t(`The server environment model override is active: ${resolvedModel}. This new thread will use that model instead of its selected model.`, `サーバーの環境変数によるモデル上書きが有効です: ${resolvedModel}。この新しいスレッドでは、選んだモデルではなくこのモデルを使います。`)}</p>}
                {newTaskAgentModelBlocked && <p className="composer-connection" role="status">{t(`Agent “${newTaskAgent.name}” requests ${newTaskAgent.model}, but the server override keeps this task on ${resolvedModel}. The Agent instructions are selected; its model override is not applied.`, `Agent「${newTaskAgent.name}」のモデルは${newTaskAgent.model}ですが、サーバー上書きによりこのタスクでは${resolvedModel}を使います。Agentの指示は適用されますが、Agentのモデル上書きは適用されません。`)}</p>}
                <div className="composer-row">
                  <ComposerPlusMenu
                    groups={[
                      [
                        {
                          id: "attach-files",
                          label: t("Add files or images", "ファイル・画像を追加"),
                          hint: t("Images, PDF, Office, text, code", "画像・PDF・Office・テキスト・コード"),
                          icon: <Paperclip size={15} />,
                          disabled: sending || attaching || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId],
                          onSelect: () => newSectionFileInputRef.current?.click(),
                        },
                        ...(activeNewDraft?.cwd.trim() && window.wails?.Dialogs?.OpenFile ? [{
                          id: "attach-project",
                          label: t("Add files from project", "プロジェクト内のファイルを追加"),
                          icon: <Folder size={15} />,
                          disabled: sending || attaching || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId],
                          onSelect: () => void openNewSectionAttachmentPicker(),
                        }] : []),
                      ],
                      [
                        ...taskStarterChoices(t).map((choice) => ({
                          id: `task-starter-${choice.id}`,
                          label: choice.label,
                          hint: choice.hint,
                          icon: <Sparkles size={15} />,
                          disabled: sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId],
                          onSelect: () => {
                            setNewDrafts((value) => {
                              const current = value[activeTab.sectionId] || activeNewDraft;
                              if (!current) return value;
                              return { ...value, [activeTab.sectionId]: { ...current, text: appendTaskStarterPrompt(current.text, choice.id as TaskStarter, language === "ja"), mode: "plan" } };
                            });
                          },
                        })),
                        {
                          id: "goal-toggle",
                          label: t("Goal and automatic continuation", "目標と自動継続"),
                          icon: <Target size={15} />,
                          checked: newSectionGoalOpenVisible,
                          disabled: sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId],
                          onSelect: () => setNewSectionGoalOpen((value) => ({ ...value, [activeTab.sectionId]: !newSectionGoalOpenVisible })),
                        },
                      ],
                    ] satisfies ComposerMenuGroup[]}
                    disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]}
                  />
                  <textarea ref={newSectionComposerRef} aria-label={t("New task", "新しいタスク")} disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]} placeholder={t("Describe the outcome you want…", "実現したいことを入力…")} onPaste={(event) => { if (extractTransferFiles(event.clipboardData).length) { handleNewSectionComposerPaste(event); return; } newSectionAssist.onPasteText(event, event.clipboardData?.getData("text/plain") || ""); }} {...newSectionAssist.textareaProps} value={activeNewDraft?.text || ""} onChange={(event) => { setNewSectionNotices((value) => value[activeTab.sectionId] ? { ...value, [activeTab.sectionId]: "" } : value); setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft!, text: event.target.value } })); newSectionAssist.syncCaret(); }} onSelect={() => newSectionAssist.syncCaret()} onClick={() => newSectionAssist.syncCaret()} onKeyDown={(event) => { if (newSectionAssist.onKeyDown(event)) return; if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void sendNewSection(); } }}/>
                  <SendButton
                    state={sending ? "sending" : "idle"}
                    label={t("Start task", "タスクを開始")}
                    stopLabel={t("Stop", "止める")}
                    disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId] || !conn.connected || !activeNewDraft?.text.trim() || newSectionImageModelUnsupported || (!!activeNewDraft && !!goalPlanError(normalizeGoalPlan(activeNewDraft)))}
                    onSend={() => void sendNewSection()}
                    onStop={() => {}}
                  />
                </div>
              </div>
              <div className="composer-meta">
                <span className="composer-mode"><select
                  className="composer-mode-select"
                  aria-label={t("Execution mode","実行モード")}
                  aria-describedby={modeHelpText(activeNewDraft?.mode || "build") ? "new-task-mode-help" : undefined}
                  title={modeHelpText(activeNewDraft?.mode || "build") || undefined}
                  disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]}
                  value={activeNewDraft?.mode || "build"}
                  onChange={(event) => setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft!, mode: event.target.value } }))}
                ><option value="ask">{t("Ask", "質問")}</option><option value="plan">{t("Plan", "計画")}</option><option value="build">{t("Build", "実装")}</option><option value="architect">{t("Architect", "設計")}</option></select><ChevronDown size={12} aria-hidden="true" /></span>
                {modeHelpText(activeNewDraft?.mode || "build") && <span id="new-task-mode-help" className="sr-only">{modeHelpText(activeNewDraft?.mode || "build")}</span>}
                {providerSetupNeeded && <button type="button" className="text-button composer-provider-setup" onClick={() => { setSettingsCategory("Models"); setSettings(true); }}>{t("Connect an AI provider", "AIプロバイダーを接続")}</button>}
                <ComposerModelMenu label={`${modelDisplayName(activeNewDraft?.model || resolvedModel)} ${effortLabel(activeNewDraft?.effort || "")}`}>
                  <select aria-label={t("Agent profile", "エージェント")} disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]} value={activeNewDraft?.agentName || ""} onChange={(event) => changeNewSectionAgent(event.target.value)}><option value="">{t("No Agent profile", "エージェント指定なし")}</option>{agentChoices.map((agent) => <option key={agent.id} value={agent.name}>{agent.name}</option>)}</select>
                  <select aria-label={t("Model", "モデル")} disabled={sending || newTaskModelOverridden || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]} value={newTaskModelOverridden ? resolvedModel : activeNewDraft?.model || resolvedModel} onChange={(event) => setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft!, model: event.target.value } }))}>{!modelChoices.length && <option value={newTaskModelOverridden ? resolvedModel : activeNewDraft?.model || resolvedModel}>{activeNewDraft?.model || resolvedModel || t("Choose a model after connecting", "接続後にモデルを選択")}</option>}<ModelOptions models={modelChoices} selected={newTaskModelOverridden ? resolvedModel : activeNewDraft?.model || resolvedModel} /></select>
                  <button type="button" className="composer-model-search" aria-label={t("Search models", "モデルを検索")} title={t("Search models (Alt+P)", "モデルを検索 (Alt+P)")} disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId] || !modelChoices.length} onClick={() => setModelPickerOpen(true)}><Search size={14} aria-hidden="true" />{t("Search models", "モデルを検索")}</button>
                  <select aria-label={t("Effort", "思考量")} disabled={sending || newSectionRecoveryState !== "ready" || !!newSectionRecoveryConflicts[activeTab.sectionId]} value={activeNewDraft?.effort || ""} onChange={(event) => setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft!, effort: event.target.value } }))}><option value="">{t("Auto effort", "自動")}</option><option value="low">{t("Low effort", "低")}</option><option value="medium">{t("Medium effort", "中")}</option><option value="high">{t("High effort", "高")}</option></select>
                </ComposerModelMenu>
              </div>
            </div>
          </div>
        ) : !conn.connected ? (
          <div className="disconnected">
            <div className="empty-symbol">
              <Unplug size={27} />
            </div>
            <h1>{desktopBridgeState === "unavailable" ? t("CreateCode browser connection unavailable", "CreateCodeブラウザー接続を利用できません") : serverBusy ? t("The server is busy", "サーバーが混み合っています") : canAutoReconnect && conn.errorCode === "server_unavailable" ? t("Reconnecting to your server", "サーバーに再接続しています") : t("A workspace for your next idea.", "次の作業を始めましょう。")}</h1>
            <p>
              {desktopBridgeState === "unavailable"
                ? t("This page cannot reach the local CreateCode bridge. Start the desktop app or browser verification host, then retry. The API server alone cannot connect this page.", "このページからCreateCodeのローカル接続ブリッジへ到達できません。デスクトップアプリまたはブラウザー検証ホストを起動して再試行してください。APIサーバーだけではこのページを接続できません。")
                : serverBusy
                ? serverBusyText(serverBusy.status, busySecondsLeft(serverBusy.retryAt, busyClock), t)
                : canAutoReconnect && conn.errorCode === "server_unavailable"
                ? t("CreateCode is retrying the connection automatically. Your workspace data stays on the server.", "CreateCodeが自動で再接続を試みています。作業データはサーバーに保存されています。")
                : t("Connect to your CreateCode server to pick up your threads, follow running tasks, and work with your files.", "CreateCodeサーバーに接続して、スレッドを開き、実行中のタスクを確認し、ファイルを操作します。")}
            </p>
            {!canAutoReconnect && apiState !== "auth-error" && desktopBridgeState !== "unavailable" && <p className="capability-note">{t("The desktop connects to a CreateCode server that is already running. It does not install or start the server.", "Desktopは起動済みのCreateCodeサーバーに接続します。サーバーのインストールや起動は行いません。")}</p>}
            {apiState === "auth-error" && <p role="alert" className="field-error">{t("Authentication failed. Check your server token, then reconnect.", "認証に失敗しました。サーバートークンを確認して再接続してください。")}</p>}
            <button className="primary" onClick={() => desktopBridgeState === "unavailable" ? void probeDesktopConnection(true) : serverBusy ? retryBusyNow() : setSettings(true)}>
              {desktopBridgeState === "unavailable" ? t("Retry desktop connection", "デスクトップ接続を再試行") : serverBusy ? t("Retry now", "今すぐ再試行") : canAutoReconnect && conn.errorCode === "server_unavailable" ? t("Connection settings", "接続設定") : t("Connect a server", "サーバーに接続")} <ChevronRight size={16} />
            </button>
            <span className="subtle">{t("Your workspace stays on your server.", "作業データはサーバーに保存されます。")}</span>
          </div>
        ) : activeTab?.kind !== "session" ? (
          <Suspense fallback={null}>
            {activeTab?.kind !== "project" && <h1 className="sr-only">{t("Home", "ホーム")}</h1>}
            <NextHome
              key={activeTab?.kind === "project" ? `project:${activeTab.path}` : "home"}
              scope={activeTab?.kind === "project" ? { path: activeTab.path } : undefined}
              header={activeProjectHeader}
              serverURL={conn.baseURL}
              data={{ approvals, questions, plans: plansWaiting, runs, sessions, projects, notices, sessionProjects, approvalsState, questionsState, noticesState, statusAt, loading, runState, connected: apiState === "online" || apiState === "partial" }}
              actions={{ openSession, openSchedules, newSection: () => { createNewSection(); }, refresh: () => { void refresh(); }, stopRun: (run) => { void cancelRun(run.ID); }, openProject: (path) => { openProject(path); }, addProject: () => setAddProjectOpen(true), openNotice: (notice) => { void readNotice(notice); }, readAllNotices: () => { void readAllNotifications(); }, openSettings: () => { setSettingsCategory("Connection"); setSettings(true); }, resolveNotice, openProjectGit: (path) => { if (openProject(path)) setWorkspaceOpen(true); } }}
              firstRun={activeTab?.kind !== "project" && shouldShowFirstRunGuide({ connected: apiState === "online", ready: runState === "ready" && !loading, projectView: false, editingHome: false, hasSections: sessions.length > 0 || prefs.appTabs.some((tab) => tab.kind === "new"), hasWork: !!(projects.length || sessions.length || runs.length || notices.length || approvals.length) })
                ? <FirstRunGuide onAddProject={() => setAddProjectOpen(true)} onCreateSection={() => { createNewSection(); }} providerSetupNeeded={providerSetupNeeded} onOpenProviderSetup={() => { setSettingsCategory("Models"); setSettings(true); }} />
                : undefined}
            />
          </Suspense>
        ) : (
          <div className="conversation">
            <header className="conversation-heading">

              <h1 className="sr-only">{selected?.title || t("Thread", "スレッド")}</h1>
              <StatusStrip runs={sessionRuns} waiting={sessionWaiting} sessionID={activeSessionId} onActivate={scrollToStatusTarget} />
              <div className="conversation-options" ref={sessionOptionsRef}>
                <button
                  className="icon conversation-options-trigger"
                  type="button"
                  aria-label={t("Thread options", "スレッドのオプション")}
                  aria-haspopup="dialog"
                  aria-expanded={sessionOptionsOpen}
                  aria-controls="conversation-options-popover"
                  onClick={() => setSessionOptionsOpen((open) => !open)}
                >
                  <MoreHorizontal size={18} />
                </button>
                {sessionOptionsOpen && (
                  <div id="conversation-options-popover" className="conversation-options-popover" role="dialog" aria-label={t("Thread options", "スレッドのオプション")}>
                    {selected && (sessionRenameOpen
                      ? <NameForm label={t("Thread name", "スレッド名")} initial={selected.title || ""} busy={sessionRenameBusy} error={sessionRenameError} onSave={(title) => void renameSession(selected, title)} onCancel={() => { setSessionRenameOpen(false); setSessionRenameError(""); }} />
                      : <div className="conversation-options-actions">
                        {threadItems(selected).map((item) => <button key={item.id} type="button" className={itemClass(item)} disabled={item.disabled} title={item.title}
                          onClick={() => { if (item.id === "rename") { setSessionRenameError(""); setSessionRenameOpen(true); return; } setSessionOptionsOpen(false); item.onSelect(); }}>{item.icon}{item.label}</button>)}
                        {sessionRenameError && <small role="alert" className="name-form-error">{sessionRenameError}</small>}
                      </div>)}
                    <label className="association-control">
                      <span>{t("Associated project", "関連プロジェクト")}</span>
                      <select aria-label={t("Associated project", "関連プロジェクト")} disabled={associationLoading || associationSaving || !!currentRun || activeTab?.kind !== "session"} value={associatedProject} onChange={(event) => void changeProjectAssociation(event.target.value)}>
                        <option value="">{folderProjectName ? t(`From the folder: ${folderProjectName}`, `作業フォルダから：${folderProjectName}`) : t("None", "なし")}</option>
                        {associatedProject && !projects.some((project) => project.path === associatedProject) && <option value={associatedProject}>{associatedProject}</option>}
                        {projects.map((project) => <option key={project.path} value={project.path}>{project.name || project.path}</option>)}
                      </select>
                      <small>{t("Association does not move files or change this thread’s workspace.", "関連付けを変更しても、ファイルや作業フォルダは移動しません。")}</small>
                      {associationError && <small role="status">{associationError}</small>}
                    </label>
                    <div className="conversation-session-info">
                      <span className="conversation-session-info-row"><span className="conversation-session-info-label">{t("Folder", "フォルダ")}</span><span className="conversation-session-info-value" title={selected?.cwd || undefined}>{isTemporaryWorkspace(selected?.cwd) ? t("Temporary workspace", "一時フォルダ") : selected?.cwd}</span></span>
                      
                    </div>
                    <CompactControl
                      sessionID={activeSessionId}
                      disabledReason={currentRun ? t("Wait for the current Run to finish.", "現在の実行が終了するまでお待ちください。") : undefined}
                      compact={compactConversation}
                    />
                  </div>
                )}
              </div>
              <MarksButton messages={visibleMessages} marks={marks.marks} onJump={jumpToMessage} onToggle={marks.toggle} />
              <ContextPanelButton sessionID={activeSessionId} disabled={activeSessionId === "home"} />
              <button
                className="icon conversation-search-button"
                aria-label={t("Search this thread", "このスレッドを検索")}
                data-tooltip={t("Search this thread · ", "このスレッドを検索 · ") + shortcutLabel("Mod+F", inputPlatform)}
                onClick={() => startSearch({ originTabId: activeTab?.id || "home", scope: "session", sessionId: activeSessionId, projectPath: selected?.cwd || cwd })}
              >
                <Search size={16} />
              </button>
            </header>
            <Conversation
              sessionID={activeSessionId}
              messages={visibleMessages}
              events={events.filter((event) => event.session === activeSessionId)}
              eventHistoryState={eventHistoryState}
              runs={runs.filter((run) => run.SessionID === activeSessionId)}
              loading={messagesKey !== activeDraftKey}
              pendingPrompt={pendingPrompt}
              onCancelQueued={cancelQueued}
              onCancelRun={cancelRun}
              onResumeRun={resumeRun}
              resumingRunId={resumingRunId}
              onRetryRun={retryRun}
              retryingRunId={retryingRunId}
              queuedInstructions={queuedInstructions}
              onEditResend={editLatestPrompt}
              marks={marks.marks}
              onToggleMark={marks.toggle}
              onSendToSession={(text) => setSendTarget({ text })}
              onQuote={quoteIntoComposer}
              onDraftPrompt={draftIntoComposer}
              onFork={(id) => void openForkedSession(id)}
              opinionModels={modelChoices}
              currentModel={sessionModelResolutionCurrent ? selectedModelID : ""}
              onSecondOpinionQuote={quoteIntoComposer}
              waitingForYou={sessionWaiting.approval + sessionWaiting.question > 0}
              onRegenerate={regenerateLastReply}
              canRegenerate={!currentRun}
              onRewindTo={rewindToMessage}
              onLoadRunDetail={loadRunDetail}
              planSteps={planEventData.steps ?? []}
              onLoadExpiredApprovals={() => items<Approval>("/approvals?status=expired&limit=500", approvalOriginRef.current)}
              jumpTarget={conversationTarget?.sessionId === activeSessionId ? conversationTarget : null}
              onJumpHandled={(found) => {
                if (!found) setError(t("The original search result is no longer available in this thread.", "このスレッドでは元の検索結果を表示できません。"));
                setConversationTarget(null);
              }}
              empty={<Empty title={t("Describe a task", "何に取り組みますか？")} text={t("Describe the outcome you want. Start in Plan mode to explore your approach.", "実現したいことを入力してください。計画モードで進め方を検討できます。")} />}
            />
            <div className="composer-area">
              {runState === "loading" && sessionRuns.length === 0 && <p className="composer-connection" role="status">{t("Loading run history…", "実行履歴を読み込み中…")}</p>}
              {runState === "failed" && <p className="composer-connection" role="status">{t("Run history refresh failed", "実行履歴を更新できませんでした")}{sessionRuns.length > 0 ? t("; showing the last available data.", "。取得済みの情報を表示しています。") : t(".", "。") }</p>}
              {/* Own boundaries: without them the first load of these parts replaces the whole thread, decision box included. */}
              {!(decisionWaiting && sessionRuns.some((run) => ["pending", "queued", "running"].includes(run.Status))) && <Suspense fallback={null}><GoalSummary goal={detailsSay("goal") ? undefined : goalForLatestRun(sessionRuns)}/></Suspense>}
              {unresolvedFirstPromptRecovery?.record.warning && <div role="alert" className="field-error">
                <p>{recoveryWarningText(unresolvedFirstPromptRecovery.record.warning, t)}</p>
                {unresolvedFirstPromptRecovery.record.diagnostics?.length ? <button className="secondary" onClick={() => void navigator.clipboard.writeText(JSON.stringify({ version: 1, diagnostics: unresolvedFirstPromptRecovery.record.diagnostics }, null, 2)).catch((error: unknown) => setError(errorText(error)))}>{t("Copy diagnostic details", "診断情報をコピー")}</button> : null}
              </div>}
              {liveInjectionRecoveryState === "checking" && injectableRun && <p className="composer-connection" role="status">{t("Checking encrypted instruction recovery…", "指示の暗号化された復元情報を確認しています…")}</p>}
              {liveInjectionRecoveryState === "unavailable" && injectableRun && conn.web && <p className="composer-connection" role="status">{WEB_LIVE_INSTRUCTION_NOTICE(t)}</p>}
              {liveInjectionRecoveryState === "unavailable" && injectableRun && !conn.web && <div role="alert" className="field-error"><p>{liveInjectionRecoveryError || t("Encrypted instruction recovery is unavailable. Wait before adding text to this Run.", "指示の暗号化された復元機能を利用できません。この実行への追加はお待ちください。")}</p></div>}
              {unresolvedLiveInjectionRecovery.length > 1 && <div role="alert" className="field-error"><p>{t("Several unconfirmed instructions are saved for this thread. Review the Run history before sending more work.", "このスレッドには未確認の指示が複数保存されています。追加送信する前に実行の履歴を確認してください。")}</p></div>}
              {unresolvedLiveInjectionRecovery.length === 1 && (() => {
                const entry = unresolvedLiveInjectionRecovery[0];
                const restoredDraft = draft === entry.record.text;
                return <div role="alert" className="field-error">
                  <p>{t(`An instruction for Run ${entry.record.runID} has an unconfirmed result. Its text and retry key are encrypted on this device.`, `実行 ${entry.record.runID}に追加した指示の結果が未確認です。文章と再試行キーはこの端末で暗号化して保存しています。`)}</p>
                  <button className="secondary" disabled={sending || liveInjectionRecoveryState !== "ready"} onClick={() => restoredDraft
                    ? void checkRecoveredLiveInjection(entry)
                    : setDrafts((value) => ({ ...value, [activeDraftKey]: entry.record.text }))}>{restoredDraft ? t("Check instruction status", "指示の状態を確認") : t("Restore exact instruction", "元の指示を復元")}</button>
                </div>;
              })()}
              <PlanStepsCard steps={detailsSay("checklist") ? [] : planEventData.steps ?? []} folded={windowShape.height < PLAN_STEPS_FOLD_HEIGHT} runStatus={latestSessionRunStatus} />
              {sessionRuns.some((run) => ["pending", "queued", "running"].includes(run.Status)) && (!waitingTotal(sessionWaiting) || !!goalForLatestRun(sessionRuns)) && <Suspense fallback={null}><TodoCard key={`${conn.baseURL}:${activeSessionId}`} runs={sessionRuns} expanded={!!prefs.todoExpandedBySession[activeSessionId]} onExpandedChange={(expanded) => updatePrefs({ todoExpandedBySession: { ...prefs.todoExpandedBySession, [activeSessionId]: expanded } })} onLoadRunDetail={loadRunDetail} compact={decisionWaiting} goal={goalForLatestRun(sessionRuns)} /></Suspense>}
              {workspaceRestricted === true && <RestrictedModeNotice onReview={() => { setSettingsCategory("Memory and folder modes"); setSettings(true); }} />}
              {sandbox && sandboxFallback(sandbox) && <SandboxFallbackNotice status={sandbox} onReview={() => { setSettingsCategory("Memory and folder modes"); setSettings(true); }} />}
              <DecisionDock restricted={workspaceRestricted === true} plan={sessionPlan} planBusy={planBusy} planError={planError} onPlanDecide={decidePlan} onSwitchToBuild={switchPlanToBuild} canSwitchToBuild={mode !== "build"} onAskForRevision={askPlanRevision} approvals={sessionApprovals} onApprovalDecide={decide} onApprovalVerify={verifyApproval} approvalBusyID={decidingApproval} approvalUncertainID={uncertainApproval} questions={sessionQuestions} onQuestionAnswer={answerQuestion} onApprovalRevise={stopAndReviseApproval} />
              {injectableRun && selectedImageAttachments.length > 0 && <p className="composer-connection" role="status">{t("Images cannot be added while a Run is active. Wait for it to finish before sending the attachments.", "実行中は画像を追加できません。添付画像を送るには実行の終了を待ってください。")}</p>}
              {currentRun && !injectableRun && <p className="composer-connection" role="status">{currentRun.Status === "running" ? t("A queued job is running. Wait for it to finish before sending another prompt.", "キュー内のジョブが実行中です。別の指示は完了後に送ってください。") : t("This Run has not started yet. You can send another prompt after it finishes.", "この実行はまだ開始していません。別の指示は完了後に送ってください。")}</p>}
              {resyncing && <p className="composer-connection" role="status">{t("Synchronizing saved conversation and run state…", "会話と実行状態を同期しています…")}</p>}
              {apiState === "offline" && <p className="composer-connection offline" role="status">{t("Connection unavailable. Your draft is retained; check the connection before sending.", "接続できません。下書きは保持されています。送信前に接続を確認してください。")}</p>}
              {composerNotices[activeDraftKey] && <p className="composer-connection" role="status">{composerNotices[activeDraftKey]}</p>}
              {rewindPickerOpen && selected && (
                <RewindPicker
                  sessionID={selected.id}
                  points={rewindPoints(visibleMessages)}
                  busy={!!currentRun}
                  onClose={() => { setRewindPickerOpen(false); requestAnimationFrame(() => composerRef.current?.focus()); }}
                  onRewound={(point, result) => rewoundFromPicker(point.text, !result.code_only)}
                />
              )}
              <div
                className={`composer${sessionDropActive ? " is-drop-target" : ""}`}
                onDragEnter={handleSessionComposerDragEnter}
                onDragOver={handleSessionComposerDragOver}
                onDragLeave={handleSessionComposerDragLeave}
                onDrop={handleSessionComposerDrop}
              >
                {sessionDropActive && <p className="composer-drop-hint" role="status">{t("Drop files to attach", "ドロップして添付")}</p>}
                {selectedPDFPreviews.length > 0 && <div className="composer-pdf-previews" aria-label={t("Attached PDF previews", "添付PDFのプレビュー")}>
                  {selectedPDFPreviews.map((pdf) => <figure className="composer-pdf-preview" key={pdf.path}>
                    <img src={pdf.previewDataUrl} alt={t(`${pdf.name}, page 1 preview`, `${pdf.name}、1ページ目のプレビュー`)} />
                    <figcaption>
                      <strong title={pdf.name}>{pdf.name}</strong>
                      <span>{pdf.text.trim()
                        ? t(`${pdf.pageCount} pages · text added to draft${pdf.textTruncated ? " · text shortened" : ""}`, `${pdf.pageCount}ページ・本文を下書きに追加${pdf.textTruncated ? "・本文を一部省略" : ""}`)
                        : t(`${pdf.pageCount} pages · no text layer · OCR unavailable`, `${pdf.pageCount}ページ・文字データなし・OCR未対応`)}</span>
                    </figcaption>
                    <button type="button" className="composer-pdf-remove" aria-label={t(`Remove ${pdf.name}`, `${pdf.name}を削除`)} disabled={sending || attaching} onClick={() => removePDFPreview(pdf)}><X size={13} /></button>
                  </figure>)}
                </div>}
                {selectedImageAttachments.length > 0 && <div className="composer-image-attachments" aria-label={t("Attached images", "添付画像")}>
                  {selectedImageAttachments.map((image) => <figure className="composer-image-preview" key={image.path}>
                    <img src={image.preview} alt={image.path.split(/[\\/]/).filter(Boolean).at(-1) || image.path} />
                    <figcaption title={image.path}>{image.path.split(/[\\/]/).filter(Boolean).at(-1) || image.path}</figcaption>
                    <button type="button" aria-label={t(`Remove ${image.path}`, `${image.path}を削除`)} disabled={sending} onClick={() => setImageAttachmentsBySession((value) => ({ ...value, [imageSessionID]: (value[imageSessionID] || []).filter((item) => item.path !== image.path) }))}><X size={12} /></button>
                  </figure>)}
                </div>}
                {imageModelUnsupported && <p className="composer-connection" role="status">{t("The selected model cannot read images. Choose a model marked Vision; your attachments will stay here.", "選択中のモデルは画像を読めません。Vision対応モデルを選んでください。添付画像はここに保持されます。")}</p>}
                <input
                  ref={attachmentFileInputRef}
                  className="composer-file-input"
                  type="file"
                  multiple
                  tabIndex={-1}
                  aria-hidden="true"
                  aria-label={t("Choose files to attach", "添付するファイルを選択")}
                  onChange={(event) => {
                    const files = Array.from(event.currentTarget.files || []);
                    event.currentTarget.value = "";
                    void attachBrowserFiles(files);
                  }}
                />
                <input ref={videoFileInputRef} className="composer-file-input" type="file" accept="video/mp4,video/webm,.mp4,.webm" tabIndex={-1} aria-hidden="true" aria-label={t("Choose an MP4 or WebM video", "MP4またはWebM動画を選択")} onChange={(event) => { const files = Array.from(event.currentTarget.files || []); event.currentTarget.value = ""; void attachBrowserFiles(files); }} />
                {attachPaths.length > 0 && <div className="composer-attachment-chips" aria-label={t("Selected files", "選択したファイル")}>
                  {attachPaths.map((path) => <span className="composer-attachment-chip" key={path} title={path}>{isImageAttachmentPath(path) ? <ImageIcon size={12} /> : <FileCode2 size={12} />}<span>{path.split(/[\\/]/).filter(Boolean).at(-1) || path}</span><button type="button" aria-label={t(`Remove ${path}`, `${path}を削除`)} disabled={attaching || sending} onClick={() => setAttachPaths((current) => current.filter((item) => item !== path))}><X size={12} /></button></span>)}
                  <button type="button" className="composer-attach-submit" disabled={attaching || sending || !selected} onClick={() => void attachFiles()}>{attaching ? t("Reading attachments…", "添付ファイルを読み込み中…") : attachPaths.some((path) => !isImageAttachmentPath(path)) ? t("Add attachments", "添付を追加") : t("Add images", "画像を追加")}</button>
                </div>}
                {commandMenuOpen && !sessionAssist.listbox && <CommandPalette commands={commandMatches} activeIndex={commandActiveIndex} onSelect={insertCommand} />}
                {sessionAssist.listbox}
                {sessionAssist.chips}
                {sessionGoalOpenActive && <GoalPlanFields
                  collapsible={false}
                  value={sessionGoalPlan}
                  disabled={sending || attaching || !!currentRun || !selected}
                  lockedByRun={!!currentRun}
                  onChange={(plan) => setGoalPlansBySession((value) => ({ ...value, [activeDraftKey]: plan }))}
                />}
                {sessionModelLoading && <p className="composer-connection" role="status">{t("Checking the effective thread model…", "スレッドの実効モデルを確認中…")}</p>}
                {sessionModelFailed && <p className="composer-connection" role="alert">{t("The effective thread model could not be confirmed. Reconnect before sending or attaching images.", "スレッドの実効モデルを確認できません。再接続してから送信・画像添付してください。")}</p>}
                {selectedAgentModelBlocked && <p className="composer-connection" role="status">{t(`Agent “${selectedAgent.name}” requests ${selectedAgent.model}, but the server override keeps this conversation on ${selectedModelID}. The Agent instructions are selected; its model override is not applied.`, `Agent「${selectedAgent.name}」のモデルは${selectedAgent.model}ですが、サーバー上書きによりこの会話では${selectedModelID}を使います。Agentの指示は適用されますが、Agentのモデル上書きは適用されません。`)}</p>}
                {sessionModelSaving && <p className="composer-connection" role="status">{t("Saving the model selection…", "モデルの選択を保存中…")}</p>}
                <div className="composer-row">
                  <ComposerPlusMenu
                    groups={[
                      [
                        {
                          id: "attach-files",
                          label: t("Add files or images", "ファイル・画像を追加"),
                          hint: t("Images, PDF, Office, text, code", "画像・PDF・Office・テキスト・コード"),
                          title: t("Images: PNG, JPEG, WebP, GIF; 10 MiB each, 4 images and 20 MiB total. Images are sent to the selected model, which must support Vision.", "画像：PNG・JPEG・WebP・GIF。1件10 MiB、4枚・合計20 MiBまで。画像データを送るため、選択中のモデルがVisionに対応している必要があります。") + " " + t("PDF: 10 MiB each, 100 pages, 4 files and 20 MiB total. Selectable text (up to 250,000 characters) is added to the draft and page 1 is previewed. A scanned PDF adds only page 1 as an image; OCR is unavailable.", "PDF：1件10 MiB・100ページ、4ファイル・合計20 MiBまで。選択可能な文字（最大250,000文字）を下書きに追加し、1ページ目をプレビューします。スキャンPDFは1ページ目だけを画像として追加します。OCRには未対応です。") + " " + t("Text and code: UTF-8, 1 MiB each and 5 MiB total; contents are added to the draft.", "テキスト・コード：UTF-8、1件1 MiB・合計5 MiBまで。内容を下書きに追加します。") + " " + t("Office: DOCX body text, XLSX cell values, and PPTX slide text only; 8 files and 20 MiB total. Layout, formulas, macros, legacy formats, and embedded objects are not processed.", "Office：DOCX本文、XLSXセル値、PPTXスライド文字のみ。8ファイル・合計20 MiBまで。レイアウト・数式・マクロ・旧形式・埋め込みオブジェクトは処理しません。") + " " + t("Video: MP4/WebM, 250 MiB and 1 second–60 minutes. Four frames and duration are prepared locally; only this preview is sent, never the video file. Decoding depends on browser codecs.", "動画：MP4／WebM、250 MiB・1秒〜60分まで。4場面と動画時間を端末内で作成し、動画本体ではなくプレビューだけを送信します。再生可否はブラウザーのコーデックに依存します。"),
                          icon: <Paperclip size={15} />,
                          onSelect: () => void openAttachmentPicker(),
                          disabled: !selected || sending || attaching,
                        },
                        {
                          id: "attach-video",
                          label: t("Video preview", "動画プレビュー"),
                          icon: <Film size={15} />,
                          onSelect: () => videoFileInputRef.current?.click(),
                          disabled: !selected || sending || attaching,
                        },
                        {
                          id: "transcribe-audio",
                          label: t("Transcribe an audio file", "音声ファイルを文字にする"),
                          icon: <FileAudio size={15} />,
                          onSelect: () => voiceRef.current?.openFilePicker(),
                          disabled: !selected || sending || attaching,
                        },
                      ],
                      [
                        ...taskStarterChoices(t).map((choice) => ({
                          id: `task-starter-${choice.id}`,
                          label: choice.label,
                          hint: choice.hint,
                          icon: <Sparkles size={15} />,
                          disabled: !selected || sending || attaching || !!currentRun,
                          onSelect: () => {
                            setDrafts((value) => {
                              const current = value[activeDraftKey] || "";
                              return { ...value, [activeDraftKey]: appendTaskStarterPrompt(current, choice.id as TaskStarter, language === "ja") };
                            });
                            setMode("plan");
                            requestAnimationFrame(() => composerRef.current?.focus());
                          },
                        })),
                        {
                          id: "goal-toggle",
                          label: t("Goal and automatic continuation", "目標と自動継続"),
                          icon: <Target size={15} />,
                          checked: sessionGoalOpenActive,
                          disabled: sending || attaching || !!currentRun || !selected,
                          onSelect: () => setSessionGoalOpen((open) => !open),
                        },
                      ],
                      [
                        {
                          id: "agent-team",
                          label: t("Run with agent team", "エージェントチームで実行"),
                          icon: <UsersRound size={15} />,
                          disabled: sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || !!currentRun || !selected || !draft.trim(),
                          hint: draft.trim() ? undefined : t("Write the task first", "先に内容を入力"),
                          onSelect: () => teamRef.current?.open(),
                        },
                        {
                          id: "schedule",
                          label: t("Schedule this prompt", "この内容を予約"),
                          icon: <CalendarClock size={15} />,
                          badge: scheduleCount > 0 ? String(scheduleCount) : undefined,
                          disabled: sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || !selected,
                          onSelect: () => scheduleRef.current?.open(),
                        },
                        {
                          id: "triggers",
                          label: t("File triggers", "ファイルトリガー"),
                          icon: <Zap size={15} />,
                          badge: triggerCount > 0 ? String(triggerCount) : undefined,
                          disabled: sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || !selected,
                          onSelect: () => triggerRef.current?.open(),
                        },
                      ],
                    ] satisfies ComposerMenuGroup[]}
                    disabled={!selected || sending || attaching}
                    marked={scheduleCount > 0 || triggerCount > 0}
                    markLabel={[
                      scheduleCount > 0 ? t(`${scheduleCount} scheduled`, `予約 ${scheduleCount} 件`) : "",
                      triggerCount > 0 ? t(`${triggerCount} file ${triggerCount === 1 ? "trigger" : "triggers"}`, `トリガー ${triggerCount} 件`) : "",
                    ].filter(Boolean).join(t(", ", "・"))}
                  />
                  <textarea
                    ref={composerRef}
                    rows={1}
                    aria-label={t("Message", "メッセージ")}
                    placeholder={composerPlaceholder({ addsToRun: !!injectableRun, questionWaiting: sessionQuestions.length > 0 }, t)}
                    onPaste={(event) => {
                      if (extractTransferFiles(event.clipboardData).length) { handleSessionComposerPaste(event); return; }
                      sessionAssist.onPasteText(event, event.clipboardData?.getData("text/plain") || "");
                    }}
                    {...sessionAssist.textareaProps}
                    value={draft}
                    onChange={(e) => {
                      setComposerNotices((value) => value[activeDraftKey] ? { ...value, [activeDraftKey]: "" } : value);
                      setCommandMenuDismissed(false);
                      setCommandIndex(0);
                      setDrafts((value) => ({
                        ...value,
                        [activeDraftKey]: e.target.value,
                      }));
                      sessionAssist.syncCaret();
                    }}
                    onSelect={() => sessionAssist.syncCaret()}
                    onClick={() => sessionAssist.syncCaret()}
                    onKeyDown={(e) => {
                      if (sessionAssist.onKeyDown(e)) return;
                      if (
                        e.key === "Enter" &&
                        !e.shiftKey &&
                        !e.nativeEvent.isComposing
                      ) {
                        e.preventDefault();
                        void send();
                      }
                    }}
                  />
                  <VoiceInput
                    ref={voiceRef}
                    hideFileButton
                    disabled={sending || attaching || !selected}
                    onText={(text) => setDrafts((value) => {
                      const current = value[activeDraftKey] || "";
                      const separator = current && !/\s$/.test(current) ? " " : "";
                      return { ...value, [activeDraftKey]: `${current}${separator}${text}` };
                    })}
                  />
                  <SendButton
                    state={sending ? "sending" : (currentRun && !(injectableRun && draft.trim())) ? "running" : "idle"}
                    label={injectableRun ? t("Add instruction to current run", "現在の実行に指示を追加") : t("Send message", "メッセージを送信")}
                    stopLabel={t("Stop", "止める")}
                    title={injectableRun ? t("Add instruction to the active Run", "現在の実行に指示を追加") : undefined}
                    disabled={sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || imageModelUnsupported || sendBlockedByRun || (injectableRun !== null && selectedImageAttachments.length > 0) || (injectableRun === null && !!goalPlanError(sessionGoalPlan)) || (!draft.trim() && selectedImageAttachments.length === 0) || !selected}
                    onSend={() => void send()}
                    onStop={() => { if (currentRun) void cancelRun(currentRun.ID); }}
                  />
                </div>
              </div>
              <TeamRunControl ref={teamRef} hideTrigger sessionID={selected?.id || ""} cwd={selected?.cwd || ""} prompt={draft} disabled={sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || !!currentRun || !selected} onOpenSession={openSession} onOpenSettings={(category) => { setSettingsCategory(category); setSettings(true); }} />
              <SchedulePromptControl key={`schedules:${selected?.id || ""}`} ref={scheduleRef} hideTrigger onActiveCountChange={setScheduleCount} sessionID={selected?.id || ""} cwd={selected?.cwd || ""} prompt={draft} mode={mode} model={selectedModelID} agentName={prefs.agentsBySession[`${conn.baseURL}::${activeSessionId}`] || ""} hasAttachments={attachPaths.length > 0 || selectedImageAttachments.length > 0 || selectedPDFPreviews.length > 0} attachmentFingerprint={JSON.stringify([...attachPaths, ...selectedImageAttachments.map((image) => image.path), ...selectedPDFPreviews.map((pdf) => pdf.path)])} disabled={sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || !selected} />
              <TriggerControl key={`triggers:${selected?.id || ""}:${selected?.cwd || ""}`} ref={triggerRef} hideTrigger onActiveCountChange={setTriggerCount} sessionID={selected?.id || ""} cwd={selected?.cwd || ""} disabled={sending || attaching || sessionModelLoading || sessionModelFailed || sessionModelSaving || !selected} />
              <div className="composer-meta">
                {sessionModelOverridden && <ModelOverrideNote explanation={t(`The server ${sessionModelResolution?.source} override is active: ${selectedModelID}. Thread model changes cannot override it.`, `サーバーの${sessionModelResolution?.source}上書きが有効です: ${selectedModelID}。スレッド側では変更できません。`)} />}
                <span className="composer-mode"><select
                  className="composer-mode-select"
                  aria-label={t("Execution mode","実行モード")}
                  aria-describedby={modeHelpText(mode) ? "session-mode-help" : undefined}
                  title={modeHelpText(mode) || undefined}
                  value={mode}
                  onChange={(e) => setMode(e.target.value)}
                >
                  <option value="ask">{t("Ask", "質問")}</option>
                  <option value="plan">{t("Plan", "計画")}</option>
                  <option value="build">{t("Build", "実装")}</option>
                  <option value="architect">{t("Architect", "設計")}</option>
                </select><ChevronDown size={12} aria-hidden="true" /></span>
                {modeHelpText(mode) && <span id="session-mode-help" className="sr-only">{modeHelpText(mode)}</span>}
                {providerSetupNeeded && <button type="button" className="text-button composer-provider-setup" onClick={() => { setSettingsCategory("Models"); setSettings(true); }}>{t("Connect an AI provider", "AIプロバイダーを接続")}</button>}
                <ComposerModelMenu label={`${modelDisplayName(selectedModelID)} ${effortLabel(effort)}`} disabled={!selected}>
                  <select aria-label={t("Agent profile", "エージェント")} value={selectedAgentName} disabled={sending || !!currentRun || sessionModelSaving} onChange={(event) => void changeSessionAgent(event.target.value)}><option value="">{t("No Agent profile", "エージェント指定なし")}</option>{agentChoices.map((agent) => <option key={agent.id} value={agent.name}>{agent.name}</option>)}</select>
                  <select aria-label={t("Model", "モデル")} value={selectedModelID} disabled={sending || sessionModelLoading || sessionModelFailed || sessionModelSaving || sessionModelOverridden} onChange={(event) => void changeSessionModel(event.target.value)}><ModelOptions models={modelChoices} selected={selectedModelID} /></select>
                  <button type="button" className="composer-model-search" aria-label={t("Search models", "モデルを検索")} title={t("Search models (Alt+P)", "モデルを検索 (Alt+P)")} disabled={sending || sessionModelLoading || sessionModelFailed || sessionModelSaving || sessionModelOverridden || !modelChoices.length} onClick={() => setModelPickerOpen(true)}><Search size={14} aria-hidden="true" />{t("Search models", "モデルを検索")}</button>
                  <select aria-label={t("Effort", "思考量")} value={effort} onChange={(event) => setEffort(event.target.value)}><option value="">{t("Auto effort", "自動")}</option><option value="low">{t("Low effort", "低")}</option><option value="medium">{t("Medium effort", "中")}</option><option value="high">{t("High effort", "高")}</option></select>
                </ComposerModelMenu>
              </div>
            </div>
          </div>
        )}
        </Suspense>
        <ModelPicker
          open={modelPickerOpen}
          title={t("Switch model", "モデルを切り替え")}
          models={modelChoices}
          current={modelPickerCurrent}
          onSelect={(model) => {
            setModelPickerOpen(false);
            if (activeTab?.kind === "new") {
              if (!activeNewDraft) return;
              setNewDrafts((value) => ({ ...value, [activeTab.sectionId]: { ...activeNewDraft, model: model.id } }));
              return;
            }
            void changeSessionModel(model.id);
          }}
          onClose={() => setModelPickerOpen(false)}
        />
        {sendTarget && (
          <SendToSessionDialog
            text={sendTarget.text}
            fromTitle={selected?.title || ""}
            sessions={sessions}
            currentID={activeSessionId}
            onPick={sendMessageToSession}
            onClose={() => setSendTarget(null)}
          />
        )}
      </main>
      <Suspense fallback={workspaceVisible ? <div className="workspace-loading" role="status">{t("Loading workspace…", "作業パネルを読み込み中…")}</div> : null}>
      <Workspace
        sessionID={selected?.id || ""}
        onReply={() => { void refreshRunState(); void reloadConversation(activeSessionId); setWorkspaceVersion((value) => value + 1); }}
        connected={
          conn.connected &&
          coreApiAvailable &&
          apiState !== "offline" &&
          apiState !== "checking"
        }
        server={conn.baseURL}
        cwd={cwd}
        projectName={cwd ? sessionProjectLabel(cwd, "", projects, t) : ""}
        version={workspaceVersion + connectionVersion}
        restore={prefs.restore}
        visible={workspaceVisible}
        changes={changes}
        diff={diff}
        events={events}
        error={workspaceError}
        loading={workspaceLoading}
        onRefresh={() => void refreshWorkspace()}
        onHide={() => setWorkspaceOpen(false)}
        onConnect={() => desktopBridgeState === "unavailable" ? void probeDesktopConnection(true) : setSettings(true)}
        width={prefs.workspaceWidth}
        onWidth={(workspaceWidth) => updatePrefs({ workspaceWidth })}
        onOpenSession={(id) => openSession(id)}
        details={activeTab?.kind === "session" ? {
          place: detailsPlace,
          height: prefs.details.height,
          onHeight: (height) => updatePrefs({ details: { ...prefs.details, height } }),
          onOpen: () => updatePrefs({ details: { ...prefs.details, place: "tab" } }),
          onClose: () => updatePrefs({ details: { ...prefs.details, place: "off" } }),
          onFront: setDetailsFront,
          render: (openPanel) => <Suspense fallback={<p className="workspace-loading" role="status">{t("Loading…", "読み込み中…")}</p>}><DetailsPanel
            key={`${conn.baseURL}:${activeSessionId}`}
            sessionID={activeSessionId}
            server={conn.baseURL}
            cwd={cwd}
            connected={conn.connected}
            runs={sessionRuns}
            steps={planEventData.steps ?? []}
            version={`${workspaceVersion}:${connectionVersion}:${visibleMessages.length}:${latestSessionRunStatus}`}
            items={prefs.details.items}
            onItems={(items) => updatePrefs({ details: { ...prefs.details, items } })}
            placement={detailsPlace === "top" ? "top" : "tab"}
            onMove={detailsPlacement("top", windowShape.height) === "top" ? () => updatePrefs({ details: { ...prefs.details, place: detailsPlace === "top" ? "tab" : "top" } }) : undefined}
            onClose={detailsPlace === "top" ? () => updatePrefs({ details: { ...prefs.details, place: "off" } }) : undefined}
            onOpenPanel={openPanel}
            onOpenSession={(id) => openSession(id)}
            onOpenSchedules={() => scheduleRef.current?.open()}
          /></Suspense>,
        } : undefined}
      />
      </Suspense>
      {settings && (
        <SettingsDialog
          initial={conn}
          initialCategory={settingsCategory}
          activeConversationModel={selected && activeTab?.kind === "session" && sessionModelResolutionCurrent && !sessionModelFailed
            ? { model: selectedModelID, source: sessionModelResolution?.source || "config" }
            : undefined}
          sessions={sessions}
          sessionsLoading={loading}
          runningSessionIds={new Set(runs.filter((run) => activeStatus(run.Status)).map((run) => run.SessionID))}
          waitingSessionIds={new Set(waitingEntries(stateSources).map((item) => item.session))}
          closeMode={closeBehavior.mode}
          onCloseModeChange={closeBehavior.setMode}
          closeNativeAvailable={closeBehavior.nativeAvailable}
          workspaceCwd={cwd}
          onTryPrompt={(text) => { if (createNewSection(text, cwd)) setSettings(false); }}
          runTimeoutMinutes={prefs.runTimeoutMinutes}
          activeSessionId={activeTab?.kind === "session" ? activeTab.sessionId : ""}
          textSize={textSize}
          onTextSizeChange={changeTextSize}
          onSessionsChanged={async () => { await refresh(); }}
          onAgentsChanged={refreshAgentChoices}
          onConnectionChanging={() => {
            const unsavedNewSection = prefs.appTabs.some((tab) => {
              if (tab.kind !== "new") return false;
              const draft = newDrafts[tab.sectionId];
              if (!draft || (!draft.text && !draft.files && !draft.cwd)) return false;
              const recovered = newSectionRecoveryRecords.current.get(tab.sectionId)?.record;
              return !recovered || JSON.stringify(recovered.draft) !== JSON.stringify(draft);
            });
            if (sendingNewSectionId || unsavedNewSection) {
              setError(t("Save or safely resolve open New thread drafts before changing servers.", "サーバーを変更する前に、開いているスレッドの下書きを保存するか安全に解決してください。"));
              return false;
            }
            setCanAutoReconnect(false);
            connectionEpoch.current++;
            setConnectionVersion((value) => value + 1);
            shellInputConnectionChanging();
            return true;
          }}
          homeSettings={
            conn.connected ? (
              <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}>
              <HomeSettings value={uiSettings} onSave={saveUISettings} />
              </Suspense>
            ) : undefined
          }
          theme={prefs.theme}
          restore={prefs.restore}
          onPreferences={updatePrefs}
          onClose={() => setSettings(false)}
          onConnected={(value) => {
            setCanAutoReconnect(value.connected);
            connectionEpoch.current++;
            setApiState("checking");
            setCoreApiAvailable(false);
            setResyncing(false);
            setStream("connecting");
            setConnectionVersion((value) => value + 1);
            requestEpoch.current++;
            workspaceEpoch.current++;
            setSessions([]);
            setProjects([]);
            setProjectsLoaded(false);
            setRuns([]);
            setNotices([]);
            setRunState("loading");
            setApprovals([]);
            setQuestions([]);
            setWaitingPlans([]);
            setApprovalsState("loading");
            setQuestionsState("loading");
            setNoticesState("loading");
            setStatusAt(undefined);
            setMessages([]);
            setMessagesKey("");
            setEvents([]);
            setEventHistoryState("complete");
            setChanges([]);
            setDiff("");
            setConversationTarget(null);
            setPrefs((current) => connectPreferences(current, value.baseURL));
            setConn(value);
            if (value.connected) setSettings(false);
          }}
          onProvidersChanged={() => { void reloadModels(); }}
          onModelSelected={(model) => {
            setResolvedModel(model.id);
            setModelChoices((current) => current.some((item) => item.id === model.id) ? current : [...current, model]);
          }}
        />
      )}
      {addProjectOpen && <Suspense fallback={<div className="dialog-loading" role="status">{t("Loading…", "読み込み中…")}</div>}><AddProjectDialog onClose={() => setAddProjectOpen(false)} onAdd={addProject} /></Suspense>}
      {objectMenu && (() => {
        const content = objectMenuContent(objectMenu.target);
        if (!content) return null;
        return <MenuList key={JSON.stringify(objectMenu.target)} label={t(`Actions for ${content.heading}`, `${content.heading}の操作`)} heading={content.heading} items={content.items} at={objectMenu.at}
          onClose={(returnFocus) => { setObjectMenu(null); if (returnFocus && objectMenu.from.isConnected) objectMenu.from.focus(); }} />;
      })()}
      {naming && <Dialog className="name-dialog" title={naming.kind === "thread" ? t("Rename thread", "スレッドの名前を変更") : naming.kind === "project" ? t("Rename project", "プロジェクトの名前を変更") : t("Tab group", "タブグループ")} onClose={() => { if (!sessionRenameBusy) closeNaming(); }}>
        {naming.kind === "thread" ? <NameForm label={t("Thread name", "スレッド名")} initial={naming.session.title || ""} busy={sessionRenameBusy} error={sessionRenameError} onCancel={closeNaming}
          onSave={(title) => void renameSession(naming.session, title).then((saved) => { if (saved) setNaming(null); })} />
          : naming.kind === "project" ? <NameForm label={t("Project name", "プロジェクト名")} initial={naming.project.name} busy={sessionRenameBusy} error={sessionRenameError} onCancel={closeNaming}
            onSave={(name) => void renameProject(naming.project, name)} />
            : <NameForm label={t("Tab group name", "タブグループ名")} initial={naming.groupID} required={false} saveLabel={t("Apply group", "グループを適用")} onCancel={closeNaming}
              onSave={(group) => { setPrefs((value) => groupAppTab(value, naming.tabID, group)); setNaming(null); }} />}
        {naming.kind === "tab" && <p className="name-form-note">{t("Leave it empty to take the tab out of its group.", "空にすると、タブをグループから外します。")}</p>}
      </Dialog>}
      {promoteOpen && <Dialog title={t("Move thread to project", "スレッドをプロジェクトへ移す")} className="promote-dialog" onClose={() => { if (!promoteBusy) setPromoteOpen(false); }}>
        {promoteDone ? <>
          <p role="status">{promoteDone.cleanupWarning
            ? t(`Moved the thread to ${promoteDone.projectPath}. ${promoteDone.copied.length} file(s) copied.`, `スレッドを ${promoteDone.projectPath} へ移しました。${promoteDone.copied.length} 件のファイルをコピーしました。`)
            : t(`Moved the thread to ${promoteDone.projectPath}. ${promoteDone.copied.length} file(s) copied. The temporary folder was removed.`, `スレッドを ${promoteDone.projectPath} へ移しました。${promoteDone.copied.length} 件のファイルをコピーし、一時フォルダを削除しました。`)}</p>
          {promoteDone.cleanupWarning && <p className="field-error">{t("The temporary folder is still there. Nothing uses it any more, so you can delete it yourself.", "一時フォルダが残っています。もう使わないので、手動で削除してかまいません。")} {promoteDone.cleanupWarning}</p>}
          <p className="promote-note">{t("Checkpoints taken before the move are kept, but you cannot rewind to them.", "移す前のチェックポイントは残りますが、その地点へは巻き戻せません。")}</p>
          <div className="dialog-actions"><button type="button" className="primary" onClick={() => setPromoteOpen(false)}>{t("Close", "閉じる")}</button></div>
        </> : <>
          <p className="dialog-description">{t("Copies the temporary folder into the project folder, switches this thread's working folder to the project, and removes the temporary folder.", "一時フォルダの中身をプロジェクトのフォルダへコピーし、このスレッドの作業フォルダをプロジェクトに切り替えて、一時フォルダを削除します。")}</p>
          <label>{t("Project", "プロジェクト")}
            <select aria-label={t("Promote destination project", "移し先のプロジェクト")} value={promoteProject} disabled={promoteLoading || promoteBusy} onChange={(event) => setPromoteProject(event.target.value)}>
              {!projects.length && <option value="">{t("No projects available. Add a project first.", "プロジェクトがありません。先にプロジェクトを追加してください。")}</option>}
              {projects.map((project) => <option key={project.path} value={project.path}>{project.name || project.path}</option>)}
            </select>
          </label>
          <p className="promote-note">{t("Checkpoints taken before the move are kept, but you cannot rewind to them.", "移す前のチェックポイントは残りますが、その地点へは巻き戻せません。")}</p>
          {promotePlan?.destinationHasGit && <p className="promote-note">{t("This project is a Git working tree. Copied files will appear as uncommitted changes.", "このプロジェクトは Git の作業ツリーです。コピーしたファイルは未コミットの変更として表示されます。")}</p>}
          {promoteLoading && <p role="status">{t("Checking files…", "ファイルを確認中…")}</p>}
          {promoteError && <p className="field-error" role="alert">{promoteError}</p>}
          {promotePlan && !promoteLoading && <section className="promote-files" aria-label={t("Files in the temporary folder", "一時フォルダのファイル")}>
            <h3>{t("Files in the temporary folder", "一時フォルダのファイル")}</h3>
            {promotePlan.files.length === 0
              ? <p className="promote-note">{t("The temporary folder is empty. Only the working folder and the thread are moved.", "一時フォルダは空です。作業フォルダとスレッドだけを移します。")}</p>
              : <ul className="promote-file-list">
                {promotePlan.files.map((file) => {
                  const conflict = promotePlan.conflicts.includes(file);
                  return <li key={file}>
                    <span className="promote-file-path">{file}</span>
                    {conflict && <label className="promote-overwrite">
                      <input
                        type="checkbox"
                        aria-label={t(`Overwrite ${file}`, `${file}を上書き`)}
                        checked={promoteOverwrite.includes(file)}
                        disabled={promoteBusy}
                        onChange={(event) => setPromoteOverwrite((current) => event.target.checked ? [...new Set([...current, file])] : current.filter((item) => item !== file))}
                      />
                      {t("Overwrite existing file", "既存のファイルを上書き")}
                    </label>}
                  </li>;
                })}
              </ul>}
            {promotePlan.conflicts.length > 0 && <p className="promote-note">{t("Some files already exist in the project. Choose overwrite for every conflicting file, or cancel and move the files yourself.", "プロジェクトにすでにあるファイルがあります。衝突するファイルはすべて上書きを選ぶか、取り消して手動で移してください。")}</p>}
          </section>}
          {promoteCopied.length > 0 && <p role="status">{t("Files copied before the failure:", "失敗までにコピーしたファイル:")} {promoteCopied.join(", ")}</p>}
          <div className="dialog-actions">
            <button type="button" className="secondary" disabled={promoteBusy} onClick={() => setPromoteOpen(false)}>{t("Cancel", "キャンセル")}</button>
            <button type="button" className="primary" disabled={promoteBusy || promoteLoading || !promoteProject || !promotePlan || promotePlan.conflicts.some((file) => !promoteOverwrite.includes(file))} onClick={() => void confirmPromote()}>{promoteBusy ? t("Moving…", "移動中…") : t("Move to project", "プロジェクトへ移す")}</button>
          </div>
        </>}
      </Dialog>}
    </div>
    </div>
    <ZoomIndicator level={zoomNotice} />
    {quickSwitchOpen && (
      <QuickSwitcher
        sessions={sessions}
        projects={projects}
        associations={sessionProjects}
        currentId={activeSessionId}
        onOpenSession={(id, sessionCwd) => openSession(id, sessionCwd)}
        onOpenProject={openProject}
        onAddProject={() => setAddProjectOpen(true)}
        statusOf={(id) => sessionStatus(id, stateSources)}
        onClose={() => setQuickSwitchOpen(false)}
      />
    )}
    <AwaySummary
      sessions={sessions}
      runs={runs}
      approvals={approvals}
      questions={questions}
      plans={plansWaiting}
      notices={notices}
      place={prefs.activeTabId}
      onOpenSession={(id) => openSession(id)}
    />
    </>
  );
}

function Empty({
  title,
  text,
  action,
}: {
  title: string;
  text: string;
  action?: React.ReactNode;
}) {
  return (
    <div className="empty-state">
      <div className="empty-line" />
      <h2>{title}</h2>
      <p>{text}</p>
      {action}
    </div>
  );
}

function SettingsDialog({
  initial,
  initialCategory,
  activeConversationModel,
  sessions,
  sessionsLoading,
  runningSessionIds,
  waitingSessionIds,
  closeMode,
  onCloseModeChange,
  closeNativeAvailable,
  workspaceCwd,
  onTryPrompt,
  runTimeoutMinutes,
  activeSessionId,
  textSize,
  onTextSizeChange,
  onSessionsChanged,
  onAgentsChanged,
  theme,
  restore,
  onPreferences,
  onClose,
  onConnected,
  onModelSelected,
  onProvidersChanged,
  onConnectionChanging,
  homeSettings,
}: {
  initial: Connection;
  initialCategory: string;
  activeConversationModel?: { model: string; source: string };
  sessions: Session[];
  sessionsLoading: boolean;
  runningSessionIds: ReadonlySet<string>;
  waitingSessionIds: ReadonlySet<string>;
  closeMode: CloseMode;
  onCloseModeChange: (mode: CloseMode) => void;
  closeNativeAvailable: boolean;
  workspaceCwd: string;
  onTryPrompt: (text: string) => void;
  runTimeoutMinutes: number;
  activeSessionId: string;
  textSize: number;
  onTextSizeChange: (value: number) => void;
  onSessionsChanged: () => Promise<void>;
  onAgentsChanged: () => Promise<void>;
  homeSettings?: React.ReactNode;
  theme: "system" | "light" | "dark";
  restore: boolean;
  onPreferences: (value: Partial<ReturnType<typeof loadPreferences>>) => void;
  onClose: () => void;
  onConnected: (value: Connection) => void;
  onProvidersChanged: () => void;
  onModelSelected: (model: { id: string; name: string; group: string; free: boolean; vision: boolean }) => void;
  onConnectionChanging: () => boolean;
}) {
  const { language, setLanguage, t } = useI18n();
  const [languageSaveFailed, setLanguageSaveFailed] = useState(false);
  const [url, setURL] = useState(initial.baseURL);
  const [token, setToken] = useState("");
  const [remoteMode, setRemoteMode] = useState(!initial.localPipe);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [category, setCategory] = useState(initialCategory);

  const settingsShape = useWindowShape();
  const settingsDialogWidth = settingsShape.width <= 700 ? settingsShape.width - 16 : Math.min(1000, settingsShape.width - 64);
  const settingsLayout = settingsShape.shape === "tall" ? "switch" : settingsDialogWidth - 236 < 560 ? "select" : "split";
  const [settingsListOpen, setSettingsListOpen] = useState(true);
  const [filter, setFilter] = useState("");
  const [agentsVisited, setAgentsVisited] = useState(false);
  const [extensionsVisited, setExtensionsVisited] = useState(false);
  const [modelsVisited, setModelsVisited] = useState(false);
  const categories = ["Connection", "Appearance", "Updates", "Home and notifications", "Sessions and data", "Agents", "MCP and plugins", "Models", "Web search", "Editor and handover", "Memory and folder modes", "Folder access", "Desktop and power", "Diagnostics"];
  const settingLabels: Record<string, string[]> = {
    Connection: ["server url", "access token", "サーバー", "接続", "トークン"],
    Appearance: ["theme", "language", "text size", "font", "font size", "言語", "日本語", "テーマ", "外観", "文字", "文字の大きさ", "大きさ"],
    Updates: ["update", "release", "version", "更新", "リリース", "バージョン"],
    "Home and notifications": ["home sections", "notification retention", "news feed", "restore tabs", "desktop notifications", "os notifications", "run finished", "approval needed", "slack", "webhook", "ホーム", "通知", "ニュース", "タブ", "デスクトップ通知", "承認"],
    "Sessions and data": ["active threads", "archive threads", "restore threads", "trash threads", "スレッド", "アーカイブ", "ゴミ箱", "復元", "database size", "storage usage", "message content", "reclaimable space", "usage", "storage", "使用量", "容量", "データベース", "ストレージ", "メッセージ", "回収可能"],
    Agents: ["agent definitions", "model id", "default workspace", "system instructions", "エージェント", "モデル", "作業場所", "作業フォルダ", "指示"],
    "MCP and plugins": ["mcp servers", "claude plugins", "plugin trust", "hooks", "extensions", "skills", "connectors", "プラグイン", "サーバー", "フック", "信頼", "スキル", "接続"],
    Models: ["models", "providers", "model availability", "provider connection", "authentication", "モデル", "プロバイダー", "認証", "接続"],
    "Web search": ["searxng", "search connection", "search url", "websearch", "検索", "接続確認", "ウェブ検索"],
    "Editor and handover": ["editor command", "open in editor", "handover", "handover files", "エディタ", "コマンド", "引き継ぎ", "文書"],
    "Memory and folder modes": ["memory", "memory suggestions", "folder modes", "default mode", "メモリ", "提案", "フォルダ", "モード", "既定"],
    "Folder access": ["folder access", "outside folder", "external directory", "allow", "フォルダ", "外", "許可"],
    "Desktop and power": ["keep awake", "sleep", "desktop control", "allowed apps", "close", "tray", "quit", "スリープ", "デスクトップ操作", "許可", "閉じる", "トレイ", "終了"],
    Diagnostics: ["api logs", "server logs", "request id", "診断", "APIログ", "サーバーログ", "通信"],
  };
  const categoryLabels: Record<string, string> = { Connection: t("Connection", "接続"), Appearance: t("Appearance", "外観"), Updates: t("Updates", "更新"), "Home and notifications": t("Home and notifications", "ホームと通知"), "Sessions and data": t("Threads and data", "スレッドとデータ"), Agents: t("Agents", "エージェント"), "MCP and plugins": t("MCP and plugins", "MCPとプラグイン"), Models: t("Models", "モデル"), "Web search": t("Web search", "ウェブ検索"), "Editor and handover": t("Editor and handover", "エディタと引き継ぎ"), "Memory and folder modes": t("Memory and folder modes", "メモリとフォルダごとのモード"), "Folder access": t("Folder access", "フォルダのアクセス"), "Desktop and power": t("Desktop and power", "デスクトップと電源"), Diagnostics: t("Diagnostics", "診断") };
  const categoryDescriptions: Record<string, string> = {
    Connection: t("Connect this desktop to the server that stores your work.", "作業データを保存するサーバーにこのアプリを接続します。"),
    Appearance: t("Choose the language, theme and text size used across the app.", "アプリ全体で使う言語・テーマ・文字の大きさを選びます。"),
    Updates: t("Check for a newer CreateCode release and install it from a terminal.", "新しいCreateCodeリリースを確認し、ターミナルからインストールします。"),
    "Home and notifications": t("Choose what appears on Home and how read notifications are kept.", "ホームに表示する内容と既読通知の保存期間を設定します。"),
    "Sessions and data": t("Manage active, archived and deleted threads, and see how much storage they use.", "実行中・アーカイブ・削除したスレッドと、その使用容量を管理します。"),
    Agents: t("Manage agent definitions and their workspace behavior.", "エージェントの定義と作業フォルダの動作を管理します。"),
    "MCP and plugins": t("Connect services, and add plugins and skills for the agent to use.", "エージェントが使うサービス、プラグイン、スキルを追加します。"),
    Models: t("Choose the default model and connect providers.", "既定のモデルを選び、プロバイダーをつなぎます。"),
    "Web search": t("Let the agent look things up on the web.", "エージェントがウェブで調べものをできるようにします。"),
    "Editor and handover": t("Choose the editor command and the handover documents threads read.", "エディタのコマンドと、スレッドが読む引き継ぎ文書を設定します。"),
    "Memory and folder modes": t("Review memory suggestions and set a default mode per folder.", "メモリの提案を確認し、フォルダごとの既定モードを設定します。"),
    "Folder access": t("Let the agent use folders outside the working folder.", "作業フォルダの外のフォルダをエージェントに使わせます。"),
    "Desktop and power": t("Choose what closing the window does, keep the computer awake during runs, and allow desktop control for named apps.", "ウィンドウを閉じたときの動作、実行中のスリープ防止、指定したアプリのデスクトップ操作を設定します。"),
    Diagnostics: t("Review desktop and server records when troubleshooting.", "問題の調査に使うデスクトップとサーバーの記録を確認します。"),
  };
  const categoryIcons: Record<string, typeof Server> = { Connection: Server, Appearance: Palette, Updates: RefreshCw, "Home and notifications": Home, "Sessions and data": Folder, Agents: Bot, "MCP and plugins": Puzzle, Models: Cpu, "Web search": Search, "Editor and handover": FileCode2, "Memory and folder modes": Brain, "Folder access": FolderLock, "Desktop and power": Monitor, Diagnostics: Activity };
  const categoryGroups = [
    { label: t("General", "一般"), items: ["Connection", "Appearance", "Updates", "Desktop and power"] },
    { label: t("Work", "作業"), items: ["Home and notifications", "Sessions and data", "Editor and handover"] },
    { label: t("Projects and folders", "プロジェクトとフォルダ"), items: ["Memory and folder modes", "Folder access"] },
    { label: t("AI and integrations", "AIと連携"), items: ["Models", "Agents", "MCP and plugins", "Web search"] },
    { label: t("Advanced", "詳細"), items: ["Diagnostics"] },
  ];
  const queryText = filter.trim().toLowerCase().replaceAll("フォルダー", "フォルダ");
  const visibleCategories = categories.filter((item) => !queryText || item.toLowerCase().includes(queryText) || categoryLabels[item].toLowerCase().includes(queryText) || settingLabels[item].some((label) => label.includes(queryText)));
  const selectedCategory = visibleCategories.includes(category) ? category : visibleCategories[0] || "";
  useEffect(() => {
    if (selectedCategory === "Agents") setAgentsVisited(true);
    if (selectedCategory === "MCP and plugins") setExtensionsVisited(true);
    if (selectedCategory === "Models") setModelsVisited(true);
  }, [selectedCategory]);
  useEffect(() => {
    if (remoteMode && url === "http://createcode.local") setURL("http://127.0.0.1:8090");
  }, [remoteMode, url]);
  function selectCategory(item: string, openBody = true) {
    setCategory(item);
    if (settingsLayout === "switch" && openBody) {
      setSettingsListOpen(false);
      requestAnimationFrame(() => document.querySelector<HTMLElement>(".dialog-back")?.focus());
    }
    if (item === "Agents") setAgentsVisited(true);
    if (item === "MCP and plugins") setExtensionsVisited(true);
    if (item === "Models") setModelsVisited(true);
  }
  const currentConnection = connectionStatus(initial, t);

  const connectHint = (text: string) => (
    <div className="settings-connect-hint">
      <p>{text}</p>
      <button type="button" className="secondary" onClick={() => {
        selectCategory("Connection");

        if (settingsLayout !== "switch") requestAnimationFrame(() => document.querySelector<HTMLElement>("#settings-panel form:not([hidden]) input, #settings-panel .settings-section:not([hidden]) button")?.focus());
      }}>{t("Open Connection", "接続を開く")}</button>
    </div>
  );
  return (
    <Dialog title={t("Settings", "設定")} className="settings-dialog" onClose={onClose} backLabel={t("Back to Settings", "設定の一覧に戻る")} onBack={settingsLayout === "switch" && !settingsListOpen ? () => {
      setSettingsListOpen(true);
      requestAnimationFrame(() => document.querySelector<HTMLElement>('.settings-categories [role="tab"][aria-selected="true"]')?.focus());
    } : undefined}>
      <div className="settings-layout" data-layout={settingsLayout} data-view={settingsLayout === "switch" ? (settingsListOpen ? "list" : "body") : undefined}>
        <aside className="settings-sidebar">
          <label className="settings-search">
            <Search size={14} aria-hidden="true" />
            <input aria-label={t("Search all settings", "すべての設定を検索")} type="search" value={filter} onChange={(event) => setFilter(event.target.value)} placeholder={t("Search all settings", "すべての設定を検索")} />
          </label>
          <div className="settings-categories">

            <div
              role="tablist"
              aria-label={t("Settings categories", "設定カテゴリ")}
              aria-orientation="vertical"
              aria-owns={visibleCategories.map((item) => `settings-tab-${categories.indexOf(item)}`).join(" ")}
              style={{ display: "contents" }}
            />
            {categoryGroups.map((group) => {
              const groupItems = group.items.filter((item) => visibleCategories.includes(item));
              if (!groupItems.length) return null;
              return <section className="settings-category-group" key={group.label}>
                <h3>{group.label}</h3>
                {groupItems.map((item) => {
                  const Icon = categoryIcons[item];
                  return <button id={`settings-tab-${categories.indexOf(item)}`} key={item} type="button" role="tab" aria-controls="settings-panel" aria-selected={selectedCategory === item} tabIndex={selectedCategory === item ? 0 : -1} className={selectedCategory === item ? "active" : ""} onClick={() => selectCategory(item)} onKeyDown={(event) => {
                    const delta = event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0;
                    if (!delta) return;
                    event.preventDefault();
                    const nextIndex = (visibleCategories.indexOf(item) + delta + visibleCategories.length) % visibleCategories.length;
                    selectCategory(visibleCategories[nextIndex], false);
                    event.currentTarget.closest(".settings-categories")?.querySelectorAll<HTMLButtonElement>("[role=tab]")[nextIndex]?.focus();
                  }}><Icon size={16} aria-hidden="true" /><span>{categoryLabels[item]}</span>{settingsLayout === "switch" && <ChevronRight size={14} aria-hidden="true" />}</button>;
                })}
              </section>;
            })}
          </div>
        </aside>
        <div className="settings-main">
          <div className="settings-mobile-category">
            <label>{t("Category", "カテゴリ")}
              <select aria-label={t("Settings categories", "設定カテゴリ")} value={selectedCategory} onChange={(event) => selectCategory(event.target.value)}>
                {visibleCategories.map((item) => <option key={item} value={item}>{categoryLabels[item]}</option>)}
              </select>
            </label>
            {/* Shown only where the category sidebar (and its search) is hidden. */}
            {settingsLayout !== "switch" && <label className="settings-search">
              <Search size={14} aria-hidden="true" />
              <input aria-label={t("Search all settings", "すべての設定を検索")} type="search" value={filter} onChange={(event) => setFilter(event.target.value)} placeholder={t("Search all settings", "すべての設定を検索")} />
            </label>}
          </div>
          <div className="settings-toolbar">
            {selectedCategory && <div className="settings-main-heading">
              <h3>{categoryLabels[selectedCategory]}</h3>
            </div>}
            {selectedCategory && <p className="settings-main-description" title={categoryDescriptions[selectedCategory]}>{categoryDescriptions[selectedCategory]}</p>}
          </div>
          {!visibleCategories.length && <p className="settings-no-results">{t("No settings match this search.", "該当する設定がありません。")}</p>}
          <div className="settings-content" id="settings-panel" role="tabpanel" aria-labelledby={selectedCategory ? `settings-tab-${categories.indexOf(selectedCategory)}` : undefined}>
          {selectedCategory === "Connection" && <p className="settings-connection-status" data-tone={currentConnection.tone} role="status"><span className="settings-connection-dot" aria-hidden="true" />{currentConnection.text}</p>}
          {selectedCategory === "Connection" && initial.web && <WebConnectionSettings connection={initial} onConnected={onConnected} onConnectionChanging={onConnectionChanging} />}
          <div className="settings-section" hidden={selectedCategory !== "Connection" || remoteMode || !initial.localPipeAvailable || !!initial.web}>
            <h3>{t("Local Windows connection", "ローカルWindows接続")}</h3>
            <p>{t("This desktop connects to its bundled server through a Windows named pipe restricted to your Windows account. No server access token is needed. The same connection returns when the bundled server starts again.", "このデスクトップは同梱サーバーへWindowsユーザー専用の名前付きパイプで接続します。サーバー用アクセストークンは不要です。同梱サーバーを再起動すると同じ接続先へ再接続します。")}</p>
            {error && <p className="field-error" role="alert">{error}</p>}
            <div className="settings-inline-actions">
              <button type="button" disabled={busy} onClick={async () => {
                setBusy(true); setError("");
                try {
                  if (!onConnectionChanging()) return;
                  const value = await connect("", "", true);
                  if (!value.connected) throw new APIError(value.error || "Local server is unavailable", 503);
                  onConnected(value);
                } catch (reason) { setError(errorText(reason)); }
                finally { setBusy(false); }
              }} className="secondary">{busy ? t("Connecting…", "接続中…") : t("Reconnect local server", "ローカルサーバーに再接続")}</button>
              <button type="button" className="secondary" disabled={busy} onClick={() => setRemoteMode(true)}>{t("Use a standalone HTTP server", "単体HTTPサーバーに接続")}</button>
            </div>
          </div>
          <form
        hidden={selectedCategory !== "Connection" || (!remoteMode && !!initial.localPipeAvailable) || !!initial.web}
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          setError("");
          try {
            if (!onConnectionChanging()) return;
            const value = await connect(url, token);
            if (!value.connected)
              throw new APIError(value.error || "Connection failed", 503);
            setToken("");
            onConnected(value);
          } catch (e) {
            setError(errorText(e));
          } finally {
            setBusy(false);
          }
        }}
      >
        <div className="settings-section">
          <h3>{t("Server connection", "サーバー接続")}</h3>
          <div className="settings-field">
            <label>
              {t("Server URL", "サーバーURL")}
              <input
                autoFocus
                type="url"
                required
                aria-describedby="settings-server-url-help"
                value={url}
                onChange={(e) => setURL(e.target.value)}
                placeholder="http://127.0.0.1:8090"
              />
            </label>
            <p className="settings-field-help" id="settings-server-url-help">{t("Only loopback URLs (127.0.0.1). For a remote server, use a local tunnel.", "ループバックURL（127.0.0.1）のみ使えます。リモートのサーバーにはローカルトンネルを使ってください。")}</p>
          </div>
          <div className="settings-field">
            <label>
              {t("Access token", "アクセストークン")}
              <input
                type="password"
                autoComplete="off"
                aria-describedby="settings-token-help"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                placeholder={t("Server access token", "サーバーのアクセストークン")}
              />
            </label>
            <p className="settings-field-help" id="settings-token-help">
              {t("The token is kept only in desktop memory, not saved to settings. Enter it again after restarting the app.", "トークンは設定に保存されず、Desktopのメモリだけに保持します。アプリ再起動後は再入力が必要です。") }
            </p>
          </div>
          <details className="connection-token-help settings-disclosure">
            <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t("Where do I get the access token?", "アクセストークンはどこで取得しますか？")}</summary>
            <p>{t("The server operator configures CREATECODE_SERVE_TOKEN (or the legacy CREATECODE_TOKEN) before starting createcode serve, then provides the matching token and URL. CreateCode cannot issue or recover a server token. If it is lost, configure a new secret and restart the server.", "サーバー用トークンは、サーバー管理者がcreatecode serveの起動前にCREATECODE_SERVE_TOKEN（旧設定はCREATECODE_TOKEN）へ設定し、対応するURLと一緒に接続する人へ渡します。CreateCodeにはトークンの発行・再表示機能がありません。紛失した場合は新しい値を設定してサーバーを再起動してください。")}</p>
            <p>{t("The bundled Desktop server uses this Windows account's local connection and needs no token. For a remote server, use a secure tunnel that exposes it on a local loopback URL; this screen does not create the tunnel.", "同梱DesktopサーバーはこのWindowsアカウント専用のローカル接続を使うため、トークンは不要です。リモートサーバーには安全なトンネルを使ってローカルのループバックURLとして接続してください。この画面からトンネルは作成できません。")}</p>
          </details>
          {error && (
            <p className="field-error" role="alert">
              {error}
            </p>
          )}
          <div className="settings-inline-actions">
          <button className={connectAction(initial, url) === "reconnect" ? "secondary" : "primary"} disabled={busy || !url.trim()}>
            {busy ? t("Connecting…", "接続中…") : connectAction(initial, url) === "reconnect" ? t("Reconnect", "再接続") : t("Connect server", "サーバーに接続")}
          </button>
          {initial.localPipeAvailable && <button type="button" className="secondary" disabled={busy} onClick={async () => {
            setBusy(true); setError("");
            try {
              if (!onConnectionChanging()) return;
              const value = await connect("", "", true);
              if (!value.connected) throw new APIError(value.error || "Local server is unavailable", 503);
              setToken(""); setRemoteMode(false); onConnected(value);
            } catch (reason) { setError(errorText(reason)); }
            finally { setBusy(false); }
          }}>{t("Use this desktop's local server", "このデスクトップのローカルサーバーを使う")}</button>}
          </div>
        </div>
      </form>
      <div className="settings-section" hidden={selectedCategory !== "Appearance"}>
        <h3>{t("Language and theme", "言語とテーマ")}</h3>
        <label>{t("Language", "表示言語")}<select aria-label={t("Language", "表示言語")} value={language} onChange={(event) => setLanguageSaveFailed(!setLanguage(event.target.value as "en" | "ja"))}><option value="en">English</option><option value="ja">日本語</option></select></label>
        {languageSaveFailed && <p role="alert">{t("Language changed, but could not be saved on this device.", "言語は変更されましたが、この端末に保存できませんでした。")}</p>}
        <label>
          {t("Theme", "テーマ")}
          <select
            value={theme}
            onChange={(e) =>
              onPreferences({ theme: e.target.value as typeof theme })
            }
          >
            <option value="system">{t("Follow system", "システムに合わせる")}</option>
            <option value="light">{t("Light", "ライト")}</option>
            <option value="dark">{t("Dark", "ダーク")}</option>
          </select>
        </label>
        <div className="settings-field">
          <label>
            {t("Text size", "文字の大きさ")}
            <select
              aria-describedby="settings-text-size-help"
              value={textSize}
              onChange={(e) => onTextSizeChange(Number(e.target.value))}
            >
              <option value={90}>{t("Small 90%", "小さめ 90%")}</option>
              <option value={100}>{t("Standard 100% (default)", "標準 100%（既定）")}</option>
              <option value={110}>{t("Slightly larger 110%", "やや大きめ 110%")}</option>
              <option value={120}>{t("Larger 120%", "大きめ 120%")}</option>
              <option value={130}>{t("Extra large 130%", "特大 130%")}</option>
            </select>
          </label>
          <p className="settings-field-help" id="settings-text-size-help">
            {t("To zoom the whole screen, use Ctrl + / - (⌘ + / - on macOS).", "画面全体を拡大するときは Ctrl +／-（macOS は ⌘ +／-）が使えます。")}
          </p>
        </div>
      </div>
      <div hidden={selectedCategory !== "Home and notifications"}>{homeSettings}<NotificationSettings />{initial.connected && selectedCategory === "Home and notifications" && <Suspense fallback={null}><NotifyWebhook /></Suspense>}</div>
      {selectedCategory === "Sessions and data" && (
        initial.connected ? (
          <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><SessionManagement activeSessions={sessions} sessionsLoading={sessionsLoading} runningSessionIds={runningSessionIds} waitingSessionIds={waitingSessionIds} admin={initial.admin !== false} onSessionsChanged={onSessionsChanged} /></Suspense>
        ) : connectHint(t("Connect to a server to manage archived and trashed threads.", "アーカイブやゴミ箱のスレッドを管理するにはサーバーに接続してください。"))
      )}
      {selectedCategory === "Sessions and data" && (
        initial.connected ? <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><StorageOverview /></Suspense> : connectHint(t("Connect to a server to view storage measurements.", "ストレージを表示するにはサーバーに接続してください。"))
      )}
      {selectedCategory === "Web search" && (
        initial.connected ? <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><SearchSettings /></Suspense> : connectHint(t("Connect to a server to configure web search.", "ウェブ検索を設定するにはサーバーに接続してください。"))
      )}
      {selectedCategory === "Editor and handover" && (
        initial.connected ? (
          <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}>
            <EditorSettings cwd={workspaceCwd} />
            <HandoverSettings cwd={workspaceCwd} sessionId={activeSessionId} />
          </Suspense>
        ) : connectHint(t("Connect to a server to choose the editor and handover documents.", "エディタと引き継ぎ文書を設定するにはサーバーに接続してください。"))
      )}
      {selectedCategory === "Memory and folder modes" && (
        initial.connected ? (
          <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}>
            <WorkspaceTrustSettings cwd={workspaceCwd} />
            <SandboxSettings cwd={workspaceCwd} />
            <RunTimeLimitSettings value={runTimeoutMinutes} onChange={(minutes) => onPreferences({ runTimeoutMinutes: minutes })} />
            <MemorySettings cwd={workspaceCwd} sessionId={activeSessionId} />
            <FolderModes />
          </Suspense>
        ) : connectHint(t("Connect to a server to review memory and folder modes.", "メモリとフォルダごとのモードを確認するにはサーバーに接続してください。"))
      )}
      {selectedCategory === "Folder access" && (
        initial.connected ? (
          <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}>
            <FolderAccessSettings cwd={workspaceCwd} />
          </Suspense>
        ) : connectHint(t("Connect to a server to choose folders outside the working folder.", "作業フォルダの外のフォルダを選ぶにはサーバーに接続してください。"))
      )}
      {selectedCategory === "Desktop and power" && (
        <>
          <CloseBehaviorSetting mode={closeMode} onChange={onCloseModeChange} nativeAvailable={closeNativeAvailable} />
          {initial.connected ? <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><DesktopControlSettings /></Suspense> : connectHint(t("Connect to a server to change desktop and power settings.", "デスクトップと電源の設定を変更するにはサーバーに接続してください。"))}
        </>
      )}
      {selectedCategory === "Diagnostics" && (
        <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><DiagnosticsPanel /></Suspense>
      )}
      {selectedCategory === "Updates" && (
        <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><UpdatesPanel /></Suspense>
      )}
      {agentsVisited && <div hidden={selectedCategory !== "Agents"}>
        {initial.connected ? <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><AgentManagement onAgentsChanged={onAgentsChanged} /></Suspense> : connectHint(t("Connect to a server to manage agent definitions.", "エージェントを管理するにはサーバーに接続してください。"))}
      </div>}
      {extensionsVisited && <div hidden={selectedCategory !== "MCP and plugins"}>
        {initial.connected ? <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><Extensions cwd={workspaceCwd} onTry={onTryPrompt} /></Suspense> : connectHint(t("Connect to a server to manage MCP servers and Claude plugins.", "MCPサーバーとプラグインを管理するにはサーバーに接続してください。"))}
      </div>}
      {modelsVisited && <div hidden={selectedCategory !== "Models"}>
        {initial.connected ? <Suspense fallback={<p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}><ModelsOverview activeConversationModel={activeConversationModel} onModelSelected={onModelSelected} onProvidersChanged={onProvidersChanged} /></Suspense> : connectHint(t("Connect to a server to inspect model availability.", "モデルの利用状況を確認するにはサーバーに接続してください。"))}
      </div>}
      {!homeSettings && selectedCategory === "Home and notifications" && (
        <div className="settings-section">
          <h3>{t("On startup", "起動時")}</h3>
          <label className="check-label">
            <input
              type="checkbox"
              checked={restore}
              onChange={(e) => onPreferences({ restore: e.target.checked })}
            />
            {t("Restore tabs and workspace layout", "タブと作業パネルの配置を復元")}
          </label>
          <p>{t("When disabled, each launch starts at Home.", "無効にすると、起動時にホームを表示します。")}</p>
        </div>
      )}
          </div>
        </div>
      </div>
    </Dialog>
  );
}
function Dialog({
  title,
  className,
  children,
  onClose,
  onBack,
  backLabel,
}: {
  title: string;
  className?: string;
  children: React.ReactNode;
  onClose: () => void;
  /** Turns the title into the way back to the page it names. */
  onBack?: () => void;
  backLabel?: string;
}) {
  const { t } = useI18n();
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const node = ref.current!;
    node.showModal();
    // showModal() focuses the first button; a dialog that asks for one thing starts there.
    const start = node.querySelector<HTMLInputElement>("input[data-autofocus]");
    start?.focus();
    start?.select();
    return () => node.close();
  }, []);
  useBackdropPress(ref, onClose);
  return (
    <dialog
      ref={ref}
      className={`dialog ${className || ""}`}
      aria-label={title}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      <div className="dialog-header">
        <h2>{onBack ? <button type="button" className="dialog-back" aria-label={backLabel} onClick={onBack}><ChevronLeft size={20} aria-hidden="true" />{title}</button> : title}</h2>
        <button className="icon" aria-label={t("Close dialog", "ダイアログを閉じる")} onClick={onClose}>
          <X size={18} />
        </button>
      </div>
      <div className="dialog-body">{children}</div>
    </dialog>
  );
}

