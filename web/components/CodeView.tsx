import "server-only";
import { toJsxRuntime } from "hast-util-to-jsx-runtime";
import { Fragment, jsx, jsxs } from "react/jsx-runtime";
import { highlight, langOfPath } from "@/lib/highlight";

/** A file's text with line numbers, highlighted for its language when it has one this site knows. */
export async function CodeView({ text, path }: { text: string; path: string }) {
  const body = text.replace(/\n$/, "");
  const pre = await highlight(body, langOfPath(path));
  return (
    <div className="code-file">
      {pre ? (
        toJsxRuntime(pre, { Fragment, jsx, jsxs })
      ) : (
        <pre className="shiki plain">
          <code>
            {body.split("\n").map((l, i) => (
              <span className="line" key={i}>
                {l}
                {"\n"}
              </span>
            ))}
          </code>
        </pre>
      )}
    </div>
  );
}
