import { useEffect, useImperativeHandle, useRef, useState } from "react";
import type { Ref } from "react";
import { FileAudio, Mic, MicOff, RotateCcw, Trash2 } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";

type VoiceAvailability = { configured: boolean; model?: string };
type VoiceInputProps = { disabled?: boolean; onText: (text: string) => void; hideFileButton?: boolean; ref?: Ref<{ openFilePicker: () => void }> };

const MAX_AUDIO_BYTES = 10 * 1024 * 1024;
const MAX_RECORDING_MS = 60_000;

function formatFor(mimeType: string) {
  const mediaType = mimeType.split(";", 1)[0].toLowerCase();
  if (mediaType === "audio/mp4") return "m4a";
  if (mediaType === "audio/x-m4a") return "m4a";
  if (mediaType === "audio/ogg") return "ogg";
  if (mediaType === "audio/wav" || mediaType === "audio/x-wav") return "wav";
  if (mediaType === "audio/mpeg") return "mp3";
  if (mediaType === "audio/webm") return "webm";
  return "";
}

// Recording formats the transcription providers accept, best first. Chrome and
// Firefox record WebM/Opus; iOS Safari only records MP4/AAC. Asking for an
// unsupported type throws, so each candidate is checked with isTypeSupported.
const RECORDING_TYPES = ["audio/webm;codecs=opus", "audio/webm", "audio/mp4;codecs=mp4a.40.2", "audio/mp4", "audio/ogg;codecs=opus"];

/** The first recording type this browser supports, or "" to let it choose. */
export function pickRecordingType(isTypeSupported?: (type: string) => boolean) {
  if (!isTypeSupported) return "";
  for (const type of RECORDING_TYPES) {
    try {
      if (isTypeSupported(type)) return type;
    } catch {
      // Some engines throw for unknown codecs strings; try the next one.
    }
  }
  return "";
}

function formatFromFile(file: File) {
  const fromMime = formatFor(file.type);
  if (fromMime) return fromMime;
  const extension = file.name.split(".").at(-1)?.toLowerCase() || "";
  return ["m4a", "mp3", "mpga", "mpeg", "ogg", "wav", "webm"].includes(extension) ? extension : "";
}

function toBase64(blob: Blob) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error("Could not read the recording."));
    reader.onload = () => {
      if (typeof reader.result !== "string") return reject(new Error("Could not read the recording."));
      const comma = reader.result.indexOf(",");
      if (comma < 0) return reject(new Error("Could not prepare the recording."));
      resolve(reader.result.slice(comma + 1));
    };
    reader.readAsDataURL(blob);
  });
}

export default function VoiceInput({ disabled = false, onText, hideFileButton = false, ref }: VoiceInputProps) {
  const { t } = useI18n();
  const [availability, setAvailability] = useState<VoiceAvailability | null>(null);
  const [recording, setRecording] = useState(false);
  const [audio, setAudio] = useState<Blob | null>(null);
  const [audioName, setAudioName] = useState("");
  const [audioFormat, setAudioFormat] = useState("");
  const [audioPreviewURL, setAudioPreviewURL] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const recorder = useRef<MediaRecorder | null>(null);
  const stream = useRef<MediaStream | null>(null);
  const chunks = useRef<Blob[]>([]);
  const stopTimer = useRef<number | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let active = true;
    void json<VoiceAvailability>("/voice").then((value) => {
      if (active) setAvailability(value);
    }).catch(() => {
      if (active) setAvailability({ configured: false });
    });
    return () => {
      active = false;
      if (stopTimer.current !== null) window.clearTimeout(stopTimer.current);
      recorder.current?.stop();
      stream.current?.getTracks().forEach((track) => track.stop());
    };
  }, []);

  useEffect(() => {
    if (!audio) {
      setAudioPreviewURL("");
      return;
    }
    const url = URL.createObjectURL(audio);
    setAudioPreviewURL(url);
    return () => URL.revokeObjectURL(url);
  }, [audio]);

  async function start() {
    setError("");
    setAudio(null);
    setAudioName("");
    setAudioFormat("");
    if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === "undefined") {
      setError(t("Voice recording is not supported in this browser.", "このブラウザーは音声録音に対応していません。"));
      return;
    }
    try {
      const nextStream = await navigator.mediaDevices.getUserMedia({ audio: true });
      stream.current = nextStream;
      chunks.current = [];
      const recordingType = pickRecordingType(typeof MediaRecorder.isTypeSupported === "function" ? (type) => MediaRecorder.isTypeSupported(type) : undefined);
      const nextRecorder = recordingType ? new MediaRecorder(nextStream, { mimeType: recordingType }) : new MediaRecorder(nextStream);
      recorder.current = nextRecorder;
      nextRecorder.ondataavailable = (event) => {
        if (event.data.size) chunks.current.push(event.data);
      };
      nextRecorder.onstop = () => {
        const blob = new Blob(chunks.current, { type: nextRecorder.mimeType || recordingType || "audio/webm" });
        stream.current?.getTracks().forEach((track) => track.stop());
        stream.current = null;
        recorder.current = null;
        if (blob.size > MAX_AUDIO_BYTES) {
          setError(t("Recording is over the 10 MiB limit. Record a shorter clip.", "録音が10 MiBを超えました。短く録音してください。"));
          setAudio(null);
        } else if (blob.size) {
          setAudio(blob);
          setAudioName("Recording");
          setAudioFormat(formatFor(blob.type) || "webm");
        }
        setRecording(false);
      };
      nextRecorder.start(250);
      setRecording(true);
      stopTimer.current = window.setTimeout(() => nextRecorder.state === "recording" && nextRecorder.stop(), MAX_RECORDING_MS);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : t("Microphone access was not available.", "マイクを利用できませんでした。"));
    }
  }

  function stop() {
    if (stopTimer.current !== null) window.clearTimeout(stopTimer.current);
    stopTimer.current = null;
    if (recorder.current?.state === "recording") recorder.current.stop();
  }

  function selectAudioFile(file?: File) {
    if (!file) return;
    const format = formatFromFile(file);
    if (!format) {
      setError(t("Choose an MP3, M4A, WAV, OGG, MPGA, MPEG, or WebM audio file.", "MP3、M4A、WAV、OGG、MPGA、MPEG、WebM形式の音声ファイルを選択してください。"));
      return;
    }
    if (file.size > MAX_AUDIO_BYTES) {
      setError(t("Audio files must be 10 MiB or smaller.", "音声ファイルは10 MiB以下にしてください。"));
      return;
    }
    setError("");
    setAudio(file);
    setAudioName(file.name);
    setAudioFormat(format);
  }

  async function transcribe() {
    if (!audio || busy || disabled) return;
    setBusy(true);
    setError("");
    try {
      const result = await json<{ text: string }>("/voice/transcribe", "POST", {
        audio_base64: await toBase64(audio),
        format: audioFormat || "webm",
      });
      const text = result.text.trim();
      if (!text) throw new Error(t("No speech was recognized. You can record again.", "音声を認識できませんでした。録音し直せます。"));
      onText(text);
      setAudio(null);
      setAudioName("");
      setAudioFormat("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  const unavailable = availability?.configured !== true;
  useImperativeHandle(ref, () => ({
    openFilePicker: () => {
      if (disabled || busy || recording) return;
      if (availability === null || unavailable) {
        setError(t("Configure a transcription provider first", "先に音声認識プロバイダーを設定してください"));
        return;
      }
      fileInput.current?.click();
    },
  }), [availability, unavailable, disabled, busy, recording, t]);

  return <div className="voice-input">
    <input ref={fileInput} className="sr-only" type="file" accept="audio/webm,audio/mp4,audio/ogg,audio/wav,audio/x-wav,audio/x-m4a,audio/mpeg,.m4a,.mp3,.mpga,.mpeg,.ogg,.wav,.webm" aria-label={t("Choose an audio file", "音声ファイルを選択")} onChange={(event) => { selectAudioFile(event.currentTarget.files?.[0]); event.currentTarget.value = ""; }} />
    {!hideFileButton && <button type="button" className="voice-input-trigger" aria-label={t("Choose an audio file", "音声ファイルを選択")} title={unavailable ? t("Configure a transcription provider first", "先に音声認識プロバイダーを設定してください") : t("Choose an audio file to transcribe", "文字起こしする音声ファイルを選択")} disabled={disabled || busy || recording || availability === null || unavailable} onClick={() => fileInput.current?.click()}><FileAudio size={15} /></button>}
    <button type="button" className="voice-input-trigger" aria-label={recording ? t("Stop recording", "録音を停止") : t("Record voice input", "音声入力を録音")} title={unavailable ? t("Configure a transcription provider first", "先に音声認識プロバイダーを設定してください") : undefined} disabled={disabled || busy || availability === null || unavailable} onClick={() => recording ? stop() : void start()}>
      {recording ? <MicOff size={15} /> : <Mic size={15} />}
    </button>
    {recording && <span className="voice-input-status" role="status">{t("Recording · max 60 seconds", "録音中 · 最大60秒")}</span>}
    {audio && <div className="voice-input-review" role="group" aria-label={t("Review audio before transcription", "文字起こし前に音声を確認")}>
      <strong className="voice-input-filename" title={audioName}>{audioName}</strong>
      {audioPreviewURL && <audio className="voice-input-preview" controls preload="metadata" src={audioPreviewURL} />}
      <span>{(audio.size / 1024).toFixed(0)} KiB</span>
      <span className="voice-input-disclosure">{t("Transcribing sends this audio to the configured provider. It will not send your message.", "文字起こし時に録音を設定済みプロバイダーへ送ります。メッセージ自体は送信されません。")}</span>
      <button type="button" className="secondary" disabled={busy || disabled} onClick={() => { setAudio(null); setAudioName(""); setAudioFormat(""); }}><Trash2 size={13} />{t("Discard", "破棄")}</button>
      <button type="button" className="secondary" disabled={busy || disabled} onClick={() => void transcribe()}>{busy ? <RotateCcw size={13} className="spinning" /> : <Mic size={13} />}{t("Transcribe", "文字起こし")}</button>
    </div>}
    {error && <span className="voice-input-error" role="alert">{error}</span>}
  </div>;
}
