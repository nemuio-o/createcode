type Translate = (en: string, ja: string) => string;

/** A recovery record stores its warning in English. This is what the screen says for it. */
const words: Record<string, [en: string, ja: string]> = {
  "Session creation status expired. It will not be repeated automatically.": ["The time to confirm the new thread has passed. It is not created again automatically.", "スレッド作成の確認期限が切れました。自動では作り直しません。"],
  "The server confirmed no session was created. Review the draft and submit again.": ["The server confirmed that no thread was created. Review the draft and send it again.", "サーバーはスレッド未作成を確認しました。下書きを確認して、もう一度送信してください。"],
  "The server confirmed that no session was created. Review the draft and submit again.": ["The server confirmed that no thread was created. Review the draft and send it again.", "サーバーはスレッド未作成を確認しました。下書きを確認して、もう一度送信してください。"],
  "A session was reserved, but its creation response is missing. Check its workspace before continuing.": ["A thread was reserved, but the answer to its creation is missing. Check its folder before you continue.", "スレッドは予約されましたが、作成の応答がありません。続ける前に作業フォルダを確認してください。"],
  "The server rejected session creation. Review the fields before submitting again.": ["The server refused to create the thread. Review the draft before you send it again.", "サーバーがスレッドの作成を拒否しました。下書きを見直してから、もう一度送信してください。"],
  "The server rejected session creation. Review the section before submitting again.": ["The server refused to create the thread. Review the draft before you send it again.", "サーバーがスレッドの作成を拒否しました。下書きを見直してから、もう一度送信してください。"],
  "Session creation has no confirmed result. Automatic creation is stopped.": ["It is not confirmed whether the thread was created. It is not created again automatically.", "スレッド作成の結果を確認できません。自動作成を停止しています。"],
  "Session creation status could not be verified. Automatic creation is stopped.": ["It could not be checked whether the thread was created. It is not created again automatically.", "スレッドが作成されたか確認できませんでした。自動作成を停止しています。"],
  "Session creation did not return a verifiable session ID. Automatic creation is stopped.": ["The server did not name the new thread. It is not created again automatically.", "サーバーから新しいスレッドの番号が返りませんでした。自動作成を停止しています。"],
  "First-message status expired. It will not be submitted again automatically.": ["The first message’s status has expired. Its result is still unknown; verify whether it ran before sending again.", "最初のメッセージの確認期限が切れました。結果は未確認です。実行済みか確認するまで再送しないでください。"],
  "The first message is not confirmed. Review the session before sending again.": ["The first message is not confirmed. Review the thread before sending again.", "最初のメッセージの結果は未確認です。スレッドを確認するまで再送しないでください。"],
  "The first-message status could not be verified. Automatic sending is stopped.": ["It could not be checked whether the first message was sent. It is not sent again automatically.", "最初のメッセージが届いたか確認できませんでした。自動送信を停止しています。"],
  "The first message may have reached the server. Review server state before any further send; automatic replay is disabled.": ["The first message may have reached the server. Check the thread before you send again; it is not sent again automatically.", "最初のメッセージはサーバーに届いた可能性があります。再送する前にスレッドを確認してください。自動では再送しません。"],
  "Conflicting encrypted recovery records were retained. This section is locked until the records can be reviewed safely.": ["There are different saved copies of this draft. They are kept, and this thread is locked.", "この下書きの保存内容が複数あり、食い違っています。保存内容は残したまま、このスレッドをロックしています。"],
  "Matching encrypted recovery records were retained because stable recovery could not be saved. This section is locked until recovery is available.": ["The saved copies of this draft could not be merged. They are kept, and this thread is locked until the draft can be saved.", "この下書きの保存内容を1つにまとめられませんでした。保存内容は残したまま、保存できるようになるまでこのスレッドをロックしています。"],
  "This recovery record cannot be read. It was kept, and only this section is locked.": ["The saved copy of this draft cannot be read. It is kept, and only this thread is locked.", "この下書きの保存内容を読み取れません。保存内容は残したまま、このスレッドだけをロックしています。"],
};

export function recoveryWarningText(warning: string, t: Translate): string {
  const known = words[warning];
  return known ? t(known[0], known[1]) : warning;
}
