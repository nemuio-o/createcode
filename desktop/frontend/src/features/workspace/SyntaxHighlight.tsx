import { memo } from "react";

export type SyntaxTokenKind = "keyword" | "string" | "comment" | "number" | "literal";
export type SyntaxToken = { text: string; kind?: SyntaxTokenKind };

export type SyntaxLanguage =
  | "javascript"
  | "typescript"
  | "python"
  | "go"
  | "json"
  | "jsonc"
  | "shell"
  | "yaml"
  | "toml"
  | "css"
  | "sql"
  | "rust"
  | "java"
  | "c"
  | "cpp"
  | "csharp"
  | "ruby"
  | "php"
  | "swift"
  | "kotlin"
  | "plain";

const EXTENSION_LANGUAGE: Record<string, SyntaxLanguage> = {
  cjs: "javascript", js: "javascript", jsx: "javascript", mjs: "javascript",
  cts: "typescript", mts: "typescript", ts: "typescript", tsx: "typescript",
  py: "python", pyi: "python", pyw: "python",
  go: "go",
  json: "json", jsonc: "jsonc",
  bash: "shell", sh: "shell", zsh: "shell",
  yaml: "yaml", yml: "yaml", toml: "toml",
  css: "css", less: "css", scss: "css",
  sql: "sql", rs: "rust", java: "java",
  c: "c", h: "c", cc: "cpp", cpp: "cpp", cxx: "cpp", hpp: "cpp", hxx: "cpp",
  cs: "csharp", rb: "ruby", php: "php", swift: "swift", kt: "kotlin", kts: "kotlin",
};

const KEYWORDS: Partial<Record<SyntaxLanguage, Set<string>>> = {
  javascript: new Set("as async await break case catch class const continue debugger default delete do else export extends finally for from function get if import in instanceof let new of return set static super switch this throw try typeof var void while with yield".split(" ")),
  typescript: new Set("abstract any as asserts async await bigint boolean break case catch class const constructor continue debugger declare default delete do else enum export extends finally for from function get if implements import in infer instanceof interface is keyof let module namespace never new number object of package private protected public readonly require return satisfies set static string super switch symbol this throw try type typeof undefined unique unknown var void while with yield".split(" ")),
  python: new Set("and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return try while with yield".split(" ")),
  go: new Set("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var".split(" ")),
  shell: new Set("case coproc do done elif else esac export fi for function if in local readonly return select set shift source then time until while".split(" ")),
  yaml: new Set("false null true".split(" ")),
  toml: new Set("false true".split(" ")),
  sql: new Set("all alter and as asc begin between by case cast check column commit constraint create cross current_date current_timestamp database default delete desc distinct drop else end exists foreign from full group having in index inner insert into is join key left like limit not null offset on or order outer primary references right rollback select set table then union unique update values view when where with".split(" ")),
  rust: new Set("as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self static struct super trait true type unsafe use where while".split(" ")),
  java: new Set("abstract assert boolean break byte case catch char class const continue default do double else enum extends final finally float for goto if implements import instanceof int interface long native new package private protected public return short static strictfp super switch synchronized this throw throws transient try void volatile while".split(" ")),
  c: new Set("auto break case char const continue default do double else enum extern float for goto if inline int long register restrict return short signed sizeof static struct switch typedef union unsigned void volatile while _Bool _Complex".split(" ")),
  cpp: new Set("alignas alignof and asm auto bool break case catch char class const constexpr continue decltype default delete do double else enum explicit export extern false float for friend goto if inline int long namespace new noexcept nullptr operator private protected public register return short signed sizeof static struct switch template this throw true try typedef typeid typename union unsigned using virtual void volatile wchar_t while".split(" ")),
  csharp: new Set("abstract as async await base bool break byte case catch char checked class const continue decimal default delegate do double else enum event explicit extern false finally fixed float for foreach goto if implicit in int interface internal is lock long namespace new null object operator out override params private protected public readonly ref return sbyte sealed short sizeof stackalloc static string struct switch this throw true try typeof uint ulong unchecked unsafe ushort using virtual void volatile while".split(" ")),
  ruby: new Set("alias and begin break case class def defined do else elsif end ensure false for if in module next nil not or redo rescue retry return self super then true undef unless until when while yield".split(" ")),
  php: new Set("abstract and array as break callable case catch class clone const continue declare default do else elseif empty enddeclare endfor endforeach endif endswitch endwhile eval exit extends final finally fn for foreach function global goto if implements include include_once instanceof insteadof interface isset list match namespace new null or print private protected public readonly require require_once return static switch throw trait try unset use var while yield".split(" ")),
  swift: new Set("associatedtype async await break case catch class continue default defer defer do else enum extension fallthrough false for func guard if import in init inout internal let nil operator private protocol public repeat return self static struct subscript super switch throw throws true try typealias var where while".split(" ")),
  kotlin: new Set("abstract actual annotation as break by catch class companion const constructor continue crossinline data delegate do else enum external false field file final finally for fun get if implements import in infix init inline inner interface internal is lateinit noinline object open operator out override package private protected public reified return sealed set super suspend tailrec this throw true try typealias val var vararg when where while".split(" ")),
};

const LITERALS: Partial<Record<SyntaxLanguage, Set<string>>> = {
  javascript: new Set("false null true undefined NaN Infinity".split(" ")),
  typescript: new Set("false null true undefined NaN Infinity".split(" ")),
  python: new Set("False None True".split(" ")),
  go: new Set("false nil true iota".split(" ")),
  json: new Set("false null true".split(" ")),
  jsonc: new Set("false null true".split(" ")),
  shell: new Set("false true".split(" ")),
  yaml: new Set("false null true".split(" ")),
  toml: new Set("false true".split(" ")),
  rust: new Set("false None Some true".split(" ")),
  java: new Set("false null true".split(" ")),
  c: new Set("false NULL true".split(" ")),
  cpp: new Set("false nullptr NULL true".split(" ")),
  csharp: new Set("false null true".split(" ")),
  ruby: new Set("false nil true".split(" ")),
  php: new Set("false null true".split(" ")),
  swift: new Set("false nil true".split(" ")),
  kotlin: new Set("false null true".split(" ")),
};

const LINE_COMMENTS: Partial<Record<SyntaxLanguage, string[]>> = {
  javascript: ["//"], typescript: ["//"], go: ["//"], jsonc: ["//"],
  python: ["#"], shell: ["#"], yaml: ["#"], toml: ["#"],
  sql: ["--"], rust: ["//"], java: ["//"], c: ["//"], cpp: ["//"],
  csharp: ["//"], ruby: ["#"], php: ["#", "//"], swift: ["//"], kotlin: ["//"],
};

const BLOCK_COMMENTS: Partial<Record<SyntaxLanguage, Array<[string, string]>>> = {
  javascript: [["/*", "*/"]], typescript: [["/*", "*/"]], jsonc: [["/*", "*/"]],
  go: [["/*", "*/"]], css: [["/*", "*/"]], sql: [["/*", "*/"]], rust: [["/*", "*/"]],
  java: [["/*", "*/"]], c: [["/*", "*/"]], cpp: [["/*", "*/"]],
  csharp: [["/*", "*/"]], php: [["/*", "*/"]], swift: [["/*", "*/"]], kotlin: [["/*", "*/"]],
};

export function syntaxLanguageForPath(path: string): SyntaxLanguage {
  const basename = path.split(/[\\/]/).at(-1)?.toLowerCase() ?? "";
  if (["dockerfile", "makefile", ".bashrc", ".zshrc"].includes(basename)) return "shell";
  const dot = basename.lastIndexOf(".");
  if (dot < 0) return "plain";
  return EXTENSION_LANGUAGE[basename.slice(dot + 1)] ?? "plain";
}

function startsWithAny(source: string, index: number, markers: string[] | undefined): string | undefined {
  return markers?.find((marker) => source.startsWith(marker, index));
}

function isIdentifierStart(value: string): boolean {
  return /[A-Za-z_$]/.test(value);
}

function isIdentifierPart(value: string): boolean {
  return /[A-Za-z0-9_$]/.test(value);
}

function stringEnd(source: string, start: number, language: SyntaxLanguage): number | undefined {
  const quote = source[start];
  if (!quote || !(["'", `"`, "`"].includes(quote))) return undefined;
  if (language === "json" && quote !== `"`) return undefined;
  const triple = language === "python" && (source.startsWith("'''", start) || source.startsWith(`"""`, start));
  const delimiter = triple ? quote.repeat(3) : quote;
  const raw = language === "go" && quote === "`";
  let index = start + delimiter.length;
  while (index < source.length) {
    if (!raw && source[index] === "\\") {
      index += 2;
      continue;
    }
    if (source.startsWith(delimiter, index)) return index + delimiter.length;
    if (!triple && source[index] === "\n" && language !== "javascript" && language !== "typescript" && language !== "go" && language !== "rust" && language !== "swift" && language !== "kotlin") {
      return index;
    }
    index++;
  }
  return source.length;
}

const NUMBER = /^(?:0[xX][\da-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|(?:\d[\d_]*\.?[\d_]*|\.\d[\d_]*)(?:[eE][+-]?[\d_]+)?)(?:n)?/;

export function tokenizeCode(source: string, language: SyntaxLanguage): SyntaxToken[] {
  if (!source) return [];
  if (language === "plain") return [{ text: source }];

  const tokens: SyntaxToken[] = [];
  const keywords = KEYWORDS[language] ?? new Set<string>();
  const literals = LITERALS[language] ?? new Set<string>();
  const lineComments = LINE_COMMENTS[language] ?? [];
  const blockComments = BLOCK_COMMENTS[language] ?? [];
  const push = (text: string, kind?: SyntaxTokenKind) => {
    if (!text) return;
    const last = tokens.at(-1);
    if (last && last.kind === kind) last.text += text;
    else tokens.push(kind ? { text, kind } : { text });
  };

  let index = 0;
  while (index < source.length) {
    const lineStart = startsWithAny(source, index, lineComments);
    if (lineStart) {
      const newline = source.indexOf("\n", index + lineStart.length);
      const end = newline < 0 ? source.length : newline;
      push(source.slice(index, end), "comment");
      index = end;
      continue;
    }

    const block = blockComments.find(([open]) => source.startsWith(open, index));
    if (block) {
      const close = source.indexOf(block[1], index + block[0].length);
      const end = close < 0 ? source.length : close + block[1].length;
      push(source.slice(index, end), "comment");
      index = end;
      continue;
    }

    const quoteEnd = stringEnd(source, index, language);
    if (quoteEnd !== undefined) {
      push(source.slice(index, quoteEnd), "string");
      index = quoteEnd;
      continue;
    }

    const number = source.slice(index).match(NUMBER)?.[0];
    if (number && (/[\d]/.test(source[index]) || (source[index] === "." && /\d/.test(source[index + 1] ?? "")))) {
      push(number, "number");
      index += number.length;
      continue;
    }

    if (isIdentifierStart(source[index])) {
      let end = index + 1;
      while (end < source.length && isIdentifierPart(source[end])) end++;
      const word = source.slice(index, end);
      push(word, literals.has(word) ? "literal" : keywords.has(word) ? "keyword" : undefined);
      index = end;
      continue;
    }

    push(source[index]);
    index++;
  }
  return tokens;
}

export const SyntaxHighlight = memo(function SyntaxHighlight({ content, path }: { content: string; path: string }) {
  const language = syntaxLanguageForPath(path);
  const tokens = tokenizeCode(content, language);
  return (
    <>
      {tokens.map((token, index) => token.kind
        ? <span key={`${index}:${token.kind}`} className={`syntax-${token.kind}`}>{token.text}</span>
        : token.text)}
    </>
  );
});
