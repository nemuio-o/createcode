import assert from "node:assert/strict";
import test from "node:test";
import {
  externalGithubURL,
  githubRunState,
  githubSetupHint,
  githubSetupHintJa,
  releaseLabel,
  shortDate,
  type GithubRun,
} from "./githubModel.ts";

const run = (overrides: Partial<GithubRun> = {}): GithubRun => ({
  databaseId: 1,
  workflowName: "CI",
  status: "completed",
  conclusion: "success",
  headBranch: "main",
  headSha: "abcdef1234567",
  displayTitle: "ci",
  createdAt: "2026-01-02T03:04:05Z",
  url: "https://github.com/o/r/actions/runs/1",
  ...overrides,
});

test("githubRunState maps gh status and conclusion to a tone and short label", () => {
  assert.deepEqual(githubRunState(run({ status: "queued" })), { tone: "pending", label: "Queued" });
  assert.deepEqual(githubRunState(run({ status: "in_progress" })), { tone: "pending", label: "Running" });
  assert.deepEqual(githubRunState(run()), { tone: "ok", label: "Passed" });
  assert.deepEqual(githubRunState(run({ conclusion: "failure" })), { tone: "bad", label: "Failed" });
  assert.deepEqual(githubRunState(run({ conclusion: "timed_out" })), { tone: "bad", label: "Failed" });
  assert.deepEqual(githubRunState(run({ conclusion: "cancelled" })), { tone: "bad", label: "Cancelled" });
  assert.deepEqual(githubRunState(run({ conclusion: "skipped" })), { tone: "neutral", label: "skipped" });
});

test("githubSetupHint recognises missing gh, auth problems and non-GitHub origins", () => {
  assert.match(githubSetupHint("gh pr list: executable file not found in PATH"), /Install the GitHub CLI/);
  assert.match(githubSetupHint("error: gh auth login is required"), /gh auth login/);
  assert.match(githubSetupHint("none of the git remotes correspond to a known GitHub host"), /not a GitHub repository/);
  assert.match(githubSetupHint("gh repo view: fatal: No such remote 'origin'"), /no GitHub remote/);
  assert.equal(githubSetupHintJa(githubSetupHint("fatal: No such remote 'origin'")), "このプロジェクトには GitHub のリモート（origin）がまだありません。");
  assert.equal(githubSetupHint("some unrelated failure"), "");
});

test("externalGithubURL only allows https links on github.com without credentials", () => {
  assert.equal(externalGithubURL("https://github.com/o/r/pull/1"), "https://github.com/o/r/pull/1");
  assert.equal(externalGithubURL("http://github.com/o/r/pull/1"), "");
  assert.equal(externalGithubURL("https://evil.example/o/r"), "");
  assert.equal(externalGithubURL("https://user:pass@github.com/o/r"), "");
  assert.equal(externalGithubURL("javascript:alert(1)"), "");
  assert.equal(externalGithubURL(undefined), "");
  assert.equal(externalGithubURL("   "), "");
});

test("releaseLabel prefers the tag and shortDate tolerates junk", () => {
  assert.equal(releaseLabel({ name: "v1.0.0", tagName: "v1.0.0", publishedAt: "", isDraft: false, isPrerelease: false }), "v1.0.0");
  assert.equal(
    releaseLabel({ name: "First release", tagName: "v1.0.0", publishedAt: "", isDraft: false, isPrerelease: false }),
    "v1.0.0 · First release",
  );
  assert.equal(shortDate(""), "");
  assert.equal(shortDate("not-a-date"), "not-a-date");
});
