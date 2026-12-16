import { useEffect, useState } from "react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { ExtensionRow } from "./ExtensionParts";
import { errorText, matches } from "./extensionsModel";

type Skill = { Name: string; Description: string; Body: string; Path: string; origin: string; plugin: string };

/** Skills the agent can read when a task needs them. */
export function SkillsPanel({ query }: { query: string }) {
  const { t } = useI18n();
  const [skills, setSkills] = useState<Skill[]>();
  const [error, setError] = useState("");
  const [open, setOpen] = useState("");
  useEffect(() => {
    let alive = true;
    json<{ items: Skill[] }>("/skills").then(
      (list) => { if (alive) setSkills(list.items ?? []); },
      (reason) => { if (alive) setError(errorText(reason)); },
    );
    return () => { alive = false; };
  }, []);
  const origin = (skill: Skill) => skill.plugin ? t(`Plugin ${skill.plugin}`, `プラグイン ${skill.plugin}`)
    : skill.origin === "native" ? "CreateCode" : skill.origin === "opencode" ? "opencode" : "Claude Code";
  const shown = (skills ?? []).filter((skill) => matches(query, skill.Name, skill.Description));
  return <div className="ext-panel">
    <p className="pv-note">{t("Instructions the agent reads when a task calls for them. They come from plugins and from the folders .createcode/skills, .claude/skills, and .agents/skills.", "作業に必要なときにエージェントが読む手順書です。プラグインと、フォルダ .createcode/skills、.claude/skills、.agents/skills から読み込みます。")}</p>
    {error && <p className="pv-result" role="alert">{error}</p>}
    {skills && (shown.length ? <ul className="pv-list">
      {shown.map((skill, index) => <ExtensionRow key={skill.Path} id={`ext-skill-${index}`} name={skill.Name} detail={open === skill.Path ? origin(skill) : skill.Description || origin(skill)} open={open === skill.Path} onOpen={() => setOpen(open === skill.Path ? "" : skill.Path)}>
        {skill.Description && <p className="pv-note">{skill.Description}</p>}
        <dl className="ext-facts">
          <dt>{t("From", "入手元")}</dt><dd>{origin(skill)}</dd>
          <dt>{t("File", "ファイル")}</dt><dd>{skill.Path}</dd>
        </dl>
        <textarea className="ext-skill-body" readOnly rows={10} aria-label={t(`Contents of ${skill.Name}`, `${skill.Name} の内容`)} value={skill.Body} />
      </ExtensionRow>)}
    </ul> : <p className="ext-empty" role="status">{query ? t("Nothing matches.", "一致するものはありません。") : t("No skills yet.", "スキルはまだありません。")}</p>)}
  </div>;
}
