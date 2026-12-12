import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { PendingQuestion } from "../../api";
import { answerFor, QuestionCard, timeLeft, unansweredHint } from "./QuestionCard";
import { DecisionDock } from "./DecisionDock";

const now = Date.UTC(2026, 11, 9, 12);
const question: PendingQuestion = {
  id: "q1", session: "s1", created_at: now - 60000, expires_at: now + 4 * 60000,
  questions: [
    { header: "Scope", question: "Which part first?", options: [{ label: "Server", description: "Go API" }, { label: "Screen" }] },
    { header: "Checks", question: "Which checks?", multi_select: true, allow_custom: true, options: [{ label: "Unit tests" }, { label: "Browser" }] },
  ],
};

test("one-choice questions send one label; the own answer replaces the pick", () => {
  assert.deepEqual(answerFor({ picked: ["Server"], custom: "" }, false), ["Server"]);
  assert.deepEqual(answerFor({ picked: ["Server"], custom: "  both " }, false), ["both"]);
  assert.deepEqual(answerFor({ picked: [], custom: " " }, false), []);
});

test("several-choice questions send every pick plus the own answer", () => {
  assert.deepEqual(answerFor({ picked: ["Unit tests", "Browser"], custom: "lint" }, true), ["Unit tests", "Browser", "lint"]);
});

test("the card shows each question with pressable options, the time left and a send button that waits for answers", () => {
  const markup = renderToStaticMarkup(<QuestionCard question={question} onAnswer={async () => {}} now={() => now} />);
  assert.match(markup, /Which part first\?/);
  assert.match(markup, /Choose one\./);
  assert.match(markup, /Choose one or more\./);
  assert.equal((markup.match(/aria-pressed="false"/g) || []).length, 4);
  assert.match(markup, /Or your own answer/);
  assert.match(markup, /4 min left/);
  assert.match(markup, /<button type="submit" class="primary" disabled="" aria-describedby="[^"]+">Send answers<\/button>/);
  assert.match(markup, /class="question-why"[^>]*>Answer both questions to send</);
  assert.doesNotMatch(markup, /data-soon/);
});

test("the decision box lists a waiting question as its own kind", () => {
  const markup = renderToStaticMarkup(<DecisionDock plan={undefined} planBusy={false} planError="" onPlanDecide={async () => {}} onSwitchToBuild={() => {}} canSwitchToBuild={false} onAskForRevision={() => {}} approvals={[]} onApprovalDecide={async () => {}} onApprovalVerify={async () => {}} approvalBusyID="" approvalUncertainID="" questions={[question]} onQuestionAnswer={async () => {}} now={() => now} />);
  assert.match(markup, /decision-dock-kind">Questions</);
  assert.match(markup, /0 of 2 answered/);
  assert.match(markup, /question-card/);
});

const en = (value: string) => value;
const ja = (_en: string, value: string) => value;

test("the countdown turns urgent at two minutes and counts seconds in the last minute", () => {
  assert.equal(timeLeft(undefined, now, en), null);
  assert.deepEqual(timeLeft(now + 4 * 60000, now, en), { text: "4 min left", expired: false, soon: false, lastMinute: false, ms: 4 * 60000 });
  assert.equal(timeLeft(now + 2 * 60000, now, en)?.soon, true);
  assert.equal(timeLeft(now + 2 * 60000, now, en)?.text, "2 min left");
  assert.equal(timeLeft(now + 45000, now, en)?.text, "45 s left");
  assert.equal(timeLeft(now + 45000, now, ja)?.text, "残り 45 秒");
  assert.equal(timeLeft(now + 45000, now, en)?.lastMinute, true);
  assert.equal(timeLeft(now, now, en)?.expired, true);
  assert.equal(timeLeft((now + 90000) / 1000, now, en)?.text, "2 min left", "seconds-based expiry is read too");
});

test("the reason beside a disabled Send counts the questions still unanswered", () => {
  assert.equal(unansweredHint(1, 0, en), "Choose an answer to send");
  assert.equal(unansweredHint(2, 0, en), "Answer both questions to send");
  assert.equal(unansweredHint(2, 1, en), "Answer 1 more question to send");
  assert.equal(unansweredHint(4, 0, en), "Answer all 4 questions to send");
  assert.equal(unansweredHint(4, 2, en), "Answer 2 more questions to send");
  assert.equal(unansweredHint(2, 2, en), "");
  assert.equal(unansweredHint(2, 0, ja), "2 問とも答えると送れます");
});

test("a question close to expiry marks the countdown as soon", () => {
  const markup = renderToStaticMarkup(<QuestionCard question={{ ...question, expires_at: now + 90000 }} onAnswer={async () => {}} now={() => now} />);
  assert.match(markup, /class="question-left" data-soon="true">2 min left</);
});
