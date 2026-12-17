import { useEffect, useState } from "react";
import { json, query } from "../../../api";
import { projectKey } from "./gitSummary";
import { githubSetupHint, type GithubPullRequest, type GithubRepoInfo, type GithubRun } from "../../workspace/githubModel";

const LIMIT = 50;

export type GithubSummary =
  | { state: "none" }
  | { state: "loading" }
  | { state: "setup"; hint: string }
  | { state: "failed"; message: string }
  | { state: "ready"; repo: string; prs: GithubPullRequest[]; runs: GithubRun[]; runsFailed: boolean; truncated: boolean; fetchedAt?: number };

const message = (reason: unknown) => reason instanceof Error ? reason.message : String(reason);

export async function readGithubSummary(cwd: string): Promise<GithubSummary> {
  let info: GithubRepoInfo;
  try { info = await json<GithubRepoInfo>("/github" + query({ cwd })); }
  catch (reason) {
    const hint = githubSetupHint(message(reason));
    return hint ? { state: "setup", hint } : { state: "failed", message: message(reason) };
  }
  if (!info?.repo) return { state: "setup", hint: "This project has no GitHub origin." };
  const [prs, runs] = await Promise.allSettled([
    json<{ items: GithubPullRequest[] | null }>("/github/prs" + query({ cwd, state: "open", limit: String(LIMIT) })),
    json<{ items: GithubRun[] | null }>("/github/runs" + query({ repo: info.repo, limit: String(LIMIT) })),
  ]);
  if (prs.status === "rejected") {
    const hint = githubSetupHint(message(prs.reason));
    return hint ? { state: "setup", hint } : { state: "failed", message: message(prs.reason) };
  }
  const prItems = prs.value?.items || [];
  const runItems = runs.status === "fulfilled" ? runs.value?.items || [] : [];
  return { state: "ready", repo: info.repo, prs: prItems, runs: runItems, runsFailed: runs.status === "rejected", truncated: prItems.length >= LIMIT || runItems.length >= LIMIT, fetchedAt: Date.now() };
}

export function useGithubSummaries(paths: readonly string[], refreshKey: number): Record<string, GithubSummary> {
  const [summaries, setSummaries] = useState<Record<string, GithubSummary>>({});
  const signature = [...new Set(paths.filter(Boolean))].sort().join("\n");
  useEffect(() => {
    const wanted = signature ? signature.split("\n") : [];
    let current = true;
    // Keep the last value while reading again, so a refresh does not flash every widget to loading.
    setSummaries((all) => Object.fromEntries(wanted.map((path) => [projectKey(path), all[projectKey(path)] ?? { state: "loading" } as GithubSummary])));
    for (const path of wanted) void readGithubSummary(path).then((summary) => { if (current) setSummaries((all) => ({ ...all, [projectKey(path)]: summary })); });
    return () => { current = false; };
  }, [signature, refreshKey]);
  return summaries;
}

