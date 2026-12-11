import { useI18n } from "../../i18n";
import type { Project, Session } from "../../api";
import { SearchHighlight } from "./SearchHighlight";
import { formatSearchTimeFull } from "./searchFormat";
import type { SearchHit } from "./SearchView";

/** The detail beside the results in wide windows (screen-size plan 5-6): the
 *  whole matched text and where it lives, for the result in focus. Narrower
 *  windows hide it with CSS and keep opening results from the list. */
export function SearchDetail({ hit, term, session, project, onOpen }: {
  hit: SearchHit | undefined;
  term: string;
  session?: Session;
  project?: Project;
  onOpen: (hit: SearchHit) => void;
}) {
  const { language, t } = useI18n();
  const label = t("Result detail", "結果の詳細");
  if (!hit) return <aside className="search-detail" aria-label={label} aria-live="off"><p className="search-detail-empty">{t("Move to a result to see it here.", "結果に移動すると、ここに詳しく出ます。")}</p></aside>;
  const title = hit.title || session?.title || project?.name || hit.projectPath || hit.sessionId || t("Search result", "検索結果");
  const rows: Array<[string, string]> = [
    [t("Project", "プロジェクト"), project?.name || hit.projectPath || t("Project unavailable", "プロジェクト不明")],
    // The session is left out when it is already the heading.
    ...((session || hit.sessionId) && (session ? session.title || session.id : hit.sessionId) !== title ? [[t("Session", "セッション"), session ? session.title || session.id : hit.sessionId || ""] as [string, string]] : []),
    ...(hit.role ? [[t("Speaker", "発言者"), hit.role === "user" ? t("User", "ユーザー") : hit.role === "assistant" ? t("Assistant", "アシスタント") : hit.role] as [string, string]] : []),
    ...(hit.tool ? [[t("Tool", "ツール"), hit.tool] as [string, string]] : []),
    ...(hit.outcome ? [[t("Outcome", "結果"), hit.outcome] as [string, string]] : []),
    ...(hit.matchCount > 1 ? [[t("Matches", "一致"), String(hit.matchCount)] as [string, string]] : []),
    ...(hit.updatedAt ? [[t("Updated", "更新"), formatSearchTimeFull(hit.updatedAt, language)] as [string, string]] : []),
  ];
  return (
    <aside className="search-detail" aria-label={label} aria-live="off">
      <h3 className="search-detail-title">{title}</h3>
      <p className="search-detail-text"><SearchHighlight text={hit.snippet} term={term} /></p>
      <dl className="search-detail-facts">
        {rows.map(([name, value]) => <div key={name}><dt>{name}</dt><dd title={value}>{value}</dd></div>)}
      </dl>
      <button type="button" className="primary search-detail-open" onClick={() => onOpen(hit)}>{t("Open where it was found", "見つかった場所を開く")}</button>
    </aside>
  );
}
