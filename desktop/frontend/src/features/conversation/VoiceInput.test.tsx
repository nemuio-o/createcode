import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import VoiceInput, { pickRecordingType } from "./VoiceInput.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  Blob: dom.window.Blob,
  FileReader: dom.window.FileReader,
  IS_REACT_ACT_ENVIRONMENT: true,
});

function bridgeResponse(status: number, body: unknown) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

test("voice input sends audio only after explicit transcription and returns text to the draft", async () => {
  const originalFetch = globalThis.fetch;
  const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  const originalRecorder = Object.getOwnPropertyDescriptor(globalThis, "MediaRecorder");
  // The recording is a jsdom Blob (jsdom's FileReader only reads its own
  // Blob), but Node's URL.createObjectURL only accepts Node's Blob and throws
  // ERR_INVALID_ARG_TYPE. Stub the preview URL; restored in finally.
  const originalCreateObjectURL = URL.createObjectURL;
  const originalRevokeObjectURL = URL.revokeObjectURL;
  const previewURLs: string[] = [];
  URL.createObjectURL = () => {
    const url = `blob:http://localhost/voice-preview-${previewURLs.length}`;
    previewURLs.push(url);
    return url;
  };
  URL.revokeObjectURL = () => {};
  const apiCalls: Array<{ method: string; path: string; body?: Record<string, unknown> }> = [];
  const tracks = [{ stopped: false, stop() { this.stopped = true; } }];
  let recorderInstance: FakeRecorder | undefined;

  class FakeRecorder {
    state = "inactive";
    mimeType = "audio/webm;codecs=opus";
    ondataavailable?: (event: { data: Blob }) => void;
    onstop?: () => void;
    constructor(_stream: unknown) { recorderInstance = this; }
    start() { this.state = "recording"; }
    stop() {
      this.state = "inactive";
      this.ondataavailable?.({ data: new Blob(["synthetic audio"], { type: this.mimeType }) });
      this.onstop?.();
    }
  }

  Object.defineProperty(dom.window.navigator, "mediaDevices", {
    configurable: true,
    value: { getUserMedia: async () => ({ getTracks: () => tracks }) },
  });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  Object.defineProperty(globalThis, "MediaRecorder", { configurable: true, value: FakeRecorder });
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    const body = request.body ? JSON.parse(request.body) as Record<string, unknown> : undefined;
    apiCalls.push({ method: request.method, path: request.path, body });
    if (request.path === "/api/v1/voice" && request.method === "GET") return bridgeResponse(200, { configured: true, model: "synthetic-transcriber" });
    if (request.path === "/api/v1/voice/transcribe" && request.method === "POST") return bridgeResponse(200, { text: "  synthetic transcript  " });
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const draftUpdates: string[] = [];
  try {
    await act(async () => {
      root.render(createElement(VoiceInput, { onText: (text) => draftUpdates.push(text) }));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const record = container.querySelector<HTMLButtonElement>('[aria-label="Record voice input"]')!;
    assert.equal(record.disabled, false);
    await act(async () => { record.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(recorderInstance?.state, "recording");

    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Stop recording"]')!.click(); });
    const review = container.querySelector('[role="group"][aria-label="Review audio before transcription"]');
    assert.ok(review, container.textContent || "");
    assert.equal(review.querySelector(".voice-input-filename")?.textContent, "Recording");
    assert.equal(review.querySelector("audio")?.getAttribute("src"), previewURLs[0]);
    assert.match(container.textContent || "", /configured provider/);
    assert.equal(apiCalls.filter((call) => call.path === "/api/v1/voice/transcribe").length, 0);
    assert.deepEqual(draftUpdates, []);
    assert.equal(tracks[0].stopped, true);

    await act(async () => {
      container.querySelector<HTMLButtonElement>('button.secondary:last-child')!.click();
    });
    // Transcription reads the blob with FileReader and then calls the API, so
    // the text arrives after an unknown number of ticks. Wait for it instead of
    // a fixed delay, which fails on a busy CI runner.
    const deadline = Date.now() + 2000;
    while (draftUpdates.length === 0 && Date.now() < deadline) {
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 10)); });
    }
    assert.deepEqual(draftUpdates, ["synthetic transcript"], `${container.textContent}; calls=${JSON.stringify(apiCalls)}`);
    const transcribe = apiCalls.find((call) => call.path === "/api/v1/voice/transcribe")!;
    assert.equal(transcribe.method, "POST");
    assert.equal(transcribe.body?.format, "webm");
    assert.equal(typeof transcribe.body?.audio_base64, "string");
    assert.equal(container.querySelector('[aria-label="Review audio before transcription"]'), null);
  } finally {
    globalThis.fetch = originalFetch;
    URL.createObjectURL = originalCreateObjectURL;
    URL.revokeObjectURL = originalRevokeObjectURL;
    if (originalNavigator) Object.defineProperty(globalThis, "navigator", originalNavigator);
    else Reflect.deleteProperty(globalThis, "navigator");
    if (originalRecorder) Object.defineProperty(globalThis, "MediaRecorder", originalRecorder);
    else Reflect.deleteProperty(globalThis, "MediaRecorder");
    await act(async () => root.unmount());
    container.remove();
  }
});

test("recording uses the first audio type the browser supports (MP4 on iOS Safari)", () => {
  assert.equal(pickRecordingType(undefined), "");
  assert.equal(pickRecordingType((type) => type.startsWith("audio/webm")), "audio/webm;codecs=opus");
  assert.equal(pickRecordingType((type) => type === "audio/mp4"), "audio/mp4");
  assert.equal(pickRecordingType((type) => { if (type.includes("codecs")) throw new Error("unknown"); return type === "audio/mp4"; }), "audio/mp4");
  assert.equal(pickRecordingType(() => false), "");
});