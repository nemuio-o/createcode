import { useCallback, useEffect, useRef, useState } from "react";
import {
  CheckCircle2,
  CircleDashed,
  Clock,
  ExternalLink,
  GitBranch,
  RefreshCw,
  Tag,
  TriangleAlert,
  XCircle,
} from "lucide-react";
import { json, query } from "../../api";
import { useI18n } from "../../i18n";
import {
  externalGithubURL,
  githubRunState,
  githubSetupHint,
  githubSetupHintJa,
  releaseLabel,
  shortDate,
  type GithubPullRequest,
  type GithubRelease,
  type GithubRepoInfo,
  type GithubRun,
} from "./githubModel";

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

type LoadState = "idle" | "loading" | "ready" | "failed" | "unavailable";
type HintKind = "" | "repository" | "setup";

/** Pull requests, Actions runs and releases for the session's origin repository. */
export default function GithubPanel({
  cwd,
  sessionID,
  version,
  visible,
}: {
  cwd: string;
  sessionID: string;
  version: number;
  visible: boolean;
}) {
  const { t } = useI18n();
  const [state, setState] = useState<LoadState>(cwd ? "loading" : "idle");
  const [info, setInfo] = useState<GithubRepoInfo>();
  const [hint, setHint] = useState<HintKind>("");
  const [hintText, setHintText] = useState("");
  const [error, setError] = useState("");
  const [prs, setPrs] = useState<GithubPullRequest[]>([]);
  const [runs, setRuns] = useState<GithubRun[]>([]);
  const [runsError, setRunsError] = useState("");
  const [releases, setReleases] = useState<GithubRelease[]>([]);
  const [releasesError, setReleasesError] = useState("");
  const token = useRef(0);

  const load = useCallback(async () => {
    if (!cwd) {
      setState("idle");
      return;
    }
    const mine = ++token.current;
    const live = () => mine === token.current;
    setState("loading");
    setHint("");
    setHintText("");
    setError("");
    setRunsError("");
    setReleasesError("");
    try {
      let repoInfo: GithubRepoInfo;
      try {
        repoInfo = await json<GithubRepoInfo>("/github" + query({ cwd }));
      } catch (reason) {
        if (!live()) return;
        const detail = message(reason);
        const setup = githubSetupHint(detail);
        if (setup) {
          setHint("repository");
          setHintText(setup);
        } else setError(detail);
        setState("unavailable");
        return;
      }
      if (!live()) return;
      setInfo(repoInfo);
      const branch = repoInfo.branch === "HEAD" ? "" : repoInfo.branch;
      const [prResult, runResult, releaseResult] = await Promise.allSettled([
        json<{ items: GithubPullRequest[] | null }>(
          "/github/prs" + query({ cwd, state: "open", limit: "30" }),
        ),
        repoInfo.repo && branch
          ? json<{ items: GithubRun[] | null }>(
              "/github/runs" + query({ repo: repoInfo.repo, branch, limit: "10" }),
            )
          : Promise.resolve({ items: [] as GithubRun[] }),
        json<{ items: GithubRelease[] | null }>("/github/releases" + query({ cwd, limit: "10" })),
      ]);
      if (!live()) return;
      if (prResult.status === "fulfilled") {
        setPrs(prResult.value.items || []);
      } else {
        const detail = message(prResult.reason);
        const setup = githubSetupHint(detail);
        if (setup) {
          setHint("setup");
          setHintText(setup);
        } else setError(detail);
        setPrs([]);
      }
      if (runResult.status === "fulfilled") setRuns(runResult.value.items || []);
      else setRunsError(message(runResult.reason));
      if (releaseResult.status === "fulfilled") setReleases(releaseResult.value.items || []);
      else setReleasesError(message(releaseResult.reason));
      setState("ready");
    } catch {
      if (live()) setState("unavailable");
    }
  }, [cwd]);

  useEffect(() => {
    token.current++;
    setInfo(undefined);
    setPrs([]);
    setRuns([]);
    setReleases([]);
    setRunsError("");
    setReleasesError("");
    setHint("");
    setHintText("");
    setError("");
    setState(cwd ? "loading" : "idle");
  }, [cwd]);

  useEffect(() => {
    if (visible !== false && cwd) void load();
  }, [visible, version, cwd, load]);

  const openLink = (url: string) => {
    const safe = externalGithubURL(url);
    if (safe) window.open(safe, "_blank", "noopener,noreferrer");
  };
  const branch = info && info.branch !== "HEAD" ? info.branch : "";
  const hintMessage = hintText ? t(hintText, githubSetupHintJa(hintText)) : "";

  return (
    <section className="work-pane github-pane" aria-labelledby="github-pane-title">
      <div className="pane-heading">
        <h2 id="github-pane-title">{t("GitHub", "GitHub")}</h2>
        <span>{info?.repo || (state === "loading" ? t("Loading…", "読み込み中…") : "")}</span>
        <button
          type="button"
          className="icon"
          aria-label={t("Refresh GitHub", "GitHubを更新")}
          disabled={!cwd || state === "loading"}
          onClick={() => void load()}
        >
          <RefreshCw size={14} />
        </button>
      </div>
      {branch && <p className="capability-note"><GitBranch size={12} aria-hidden="true" /> {branch}</p>}
      {hintMessage && <p className="work-pane-hint" role="status">{hintMessage}</p>}
      {error && <p className="field-error" role="alert">{error}</p>}
      {!cwd && <p className="subtle">{t("Choose a workspace to view its GitHub repository.", "GitHubリポジトリを表示する作業場所を選択してください。")}</p>}
      {cwd && !hint && !error && state === "loading" && <p className="subtle" role="status">{t("Loading pull requests, checks and releases…", "プルリクエスト・チェック・リリースを読み込み中…")}</p>}

      {cwd && (state === "ready" || hint) && (
        <>
          <h3 className="work-pane-heading">{t("Open pull requests", "オープンなプルリクエスト")}</h3>
          {hint ? (
            <p className="subtle">{t("Pull requests load once the GitHub CLI and origin repository are set up.", "GitHub CLI と origin リポジトリを設定するとプルリクエストを読み込めます。")}</p>
          ) : prs.length === 0 ? (
            <p className="subtle">{t("No open pull requests.", "オープンなプルリクエストはありません。")}</p>
          ) : (
            <ul className="work-pane-list">
              {prs.map((pr) => (
                <li key={pr.number}>
                  <button type="button" className="work-pane-row" onClick={() => openLink(pr.url)} disabled={!externalGithubURL(pr.url)}>
                    <span>
                      <strong>#{pr.number} {pr.title}</strong>
                      <small>
                        {pr.headRefName} → {pr.baseRefName}
                        {pr.author?.login ? ` · ${pr.author.login}` : ""}
                        {pr.isDraft ? ` · ${t("Draft", "下書き")}` : ""}
                      </small>
                    </span>
                    <ExternalLink size={13} aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          )}

          <h3 className="work-pane-heading">{t("Checks on this branch", "このブランチのチェック")}</h3>
          {!branch ? (
            <p className="subtle">{t("HEAD is detached, so there is no branch to check.", "HEADが切り離されているため、確認するブランチがありません。")}</p>
          ) : runsError ? (
            <p className="field-error">{runsError}</p>
          ) : hint ? (
            <p className="subtle">{t("Checks load once the GitHub CLI is available.", "GitHub CLI を利用できるとチェックを読み込めます。")}</p>
          ) : runs.length === 0 ? (
            <p className="subtle">{t("No CI runs for this branch.", "このブランチのCI実行はありません。")}</p>
          ) : (
            <ul className="work-pane-list">
              {runs.map((run) => {
                const view = githubRunState(run);
                return (
                  <li key={run.databaseId}>
                    <button type="button" className={`work-pane-row tone-${view.tone}`} onClick={() => openLink(run.url)} disabled={!externalGithubURL(run.url)}>
                      <span className="work-pane-icon" aria-hidden="true">
                        {view.tone === "ok" ? <CheckCircle2 size={14} /> : view.tone === "bad" ? <XCircle size={14} /> : view.tone === "pending" ? <Clock size={14} /> : <CircleDashed size={14} />}
                      </span>
                      <span>
                        <strong>{run.workflowName}</strong>
                        <small>
                          {t(view.label, view.label === "Passed" ? "成功" : view.label === "Failed" ? "失敗" : view.label === "Running" ? "実行中" : view.label === "Queued" ? "待機中" : view.label)}
                          {" · "}
                          {run.headSha.slice(0, 7)}
                          {" · "}
                          {shortDate(run.createdAt)}
                        </small>
                      </span>
                      <ExternalLink size={13} aria-hidden="true" />
                    </button>
                  </li>
                );
              })}
            </ul>
          )}

          <h3 className="work-pane-heading">{t("Releases", "リリース")}</h3>
          {releasesError ? (
            <p className="field-error">{releasesError}</p>
          ) : hint ? (
            <p className="subtle">{t("Releases load once the origin repository is set up.", "origin リポジトリを設定するとリリースを読み込めます。")}</p>
          ) : releases.length === 0 ? (
            <p className="subtle">{t("No published releases.", "公開されたリリースはありません。")}</p>
          ) : (
            <ul className="work-pane-list">
              {releases.map((release) => (
                <li key={release.tagName}>
                  <button type="button" className="work-pane-row" onClick={() => openLink(release.url || "")} disabled={!externalGithubURL(release.url || "")}>
                    <span className="work-pane-icon" aria-hidden="true"><Tag size={14} /></span>
                    <span>
                      <strong>{releaseLabel(release)}</strong>
                      <small>
                        {shortDate(release.publishedAt)}
                        {release.isDraft ? ` · ${t("Draft", "下書き")}` : ""}
                        {release.isPrerelease ? ` · ${t("Pre-release", "プレリリース")}` : ""}
                      </small>
                    </span>
                    {externalGithubURL(release.url || "") ? <ExternalLink size={13} aria-hidden="true" /> : null}
                  </button>
                </li>
              ))}
            </ul>
          )}

          {hint && (
            <p className="work-pane-hint" role="note"><TriangleAlert size={12} aria-hidden="true" /> {t("Some GitHub data needs setup before it can load.", "一部のGitHubデータは設定後に読み込めます。")}</p>
          )}
        </>
      )}
    </section>
  );
}
