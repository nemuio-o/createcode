import { Children, cloneElement, Fragment, isValidElement, memo, useState, type ReactElement, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import rehypeSanitize from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import { Check, Copy } from "lucide-react";

function CodeBlock({ children }: { children: ReactNode }) {
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");
  const child = children as ReactElement<{ className?: string; children?: ReactNode }>;
  const className = child?.props?.className || "";
  const language = className.match(/language-([\w+-]+)/)?.[1] || "text";
  const source = String(child?.props?.children ?? "").replace(/\n$/, "");
  return (
    <div className="markdown-code-block">
      <div className="markdown-code-toolbar">
        <span>{language}</span>
        <button
          type="button"
          className="text-button"
          aria-label={copyState === "copied" ? "Code copied" : copyState === "failed" ? "Copy failed" : "Copy code"}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(source);
              setCopyState("copied");
              window.setTimeout(() => setCopyState("idle"), 1500);
            } catch {
              setCopyState("failed");
            }
          }}
        >
          {copyState === "copied" ? <Check size={13} /> : <Copy size={13} />}
          {copyState === "copied" ? "Copied" : copyState === "failed" ? "Copy failed" : "Copy"}
        </button>
      </div>
      <pre><code className={className}>{source}</code></pre>
    </div>
  );
}

function SafeLink({ href, children }: { href?: string; children?: ReactNode }) {
  if (!href) return <>{children}</>;
  let external = false;
  try {
    const url = new URL(href, window.location.href);
    if (!["http:", "https:", "mailto:"].includes(url.protocol)) return <>{children}</>;
    external = url.protocol === "http:" || url.protocol === "https:";
  } catch {
    return <>{children}</>;
  }
  return <a href={href} {...(external ? { target: "_blank", rel: "noopener noreferrer" } : {})}>{children}</a>;
}

/**
 * Table cells do not break inside words (styles.css), so a long path needs its
 * own break points: one after every "/" or "\\", in plain text and inline code.
 */
export function breakAfterSlashes(children: ReactNode): ReactNode {
  return Children.map(children, (child) => {
    if (typeof child === "string") {
      if (!/[\\/]/.test(child)) return child;
      const parts = child.split(/(?<=[\\/])/);
      return parts.map((part, index) => <Fragment key={index}>{part}{index < parts.length - 1 ? <wbr /> : null}</Fragment>);
    }
    if (isValidElement<{ children?: ReactNode }>(child) && child.type === "code") {
      return cloneElement(child, undefined, breakAfterSlashes(child.props.children));
    }
    return child;
  });
}

export const MarkdownMessage = memo(function MarkdownMessage({ content }: { content: string }) {
  return (
    <div className="markdown-content">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeSanitize]}
        components={{
          a: ({ href, children }) => <SafeLink href={href}>{children}</SafeLink>,
          pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
          td: ({ children, style }) => <td style={style}>{breakAfterSlashes(children)}</td>,
        }}
      >
        {content}
      </ReactMarkdown>
    </div>
  );
});
