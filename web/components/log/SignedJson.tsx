import s from "./Entry.module.css";

type Tok = { t: "key" | "str" | "num" | "lit" | "punct" | "ws" | "sig"; v: string };

/** The JSON of a message as indented tokens, each a text node React escapes; the signature's value is marked. */
function tokens(v: unknown, depth: number, out: Tok[], key?: string) {
  const pad = "  ".repeat(depth);
  if (v === null || typeof v === "boolean") out.push({ t: "lit", v: String(v) });
  else if (typeof v === "number") out.push({ t: "num", v: String(v) });
  else if (typeof v === "string") out.push({ t: key === "sig" ? "sig" : "str", v: JSON.stringify(v) });
  else if (Array.isArray(v)) {
    if (!v.length) return void out.push({ t: "punct", v: "[]" });
    out.push({ t: "punct", v: "[" });
    v.forEach((x, i) => {
      out.push({ t: "ws", v: `\n${pad}  ` });
      tokens(x, depth + 1, out);
      if (i < v.length - 1) out.push({ t: "punct", v: "," });
    });
    out.push({ t: "ws", v: `\n${pad}` }, { t: "punct", v: "]" });
  } else if (typeof v === "object") {
    const keys = Object.keys(v as object);
    if (!keys.length) return void out.push({ t: "punct", v: "{}" });
    out.push({ t: "punct", v: "{" });
    keys.forEach((k, i) => {
      out.push({ t: "ws", v: `\n${pad}  ` }, { t: "key", v: JSON.stringify(k) }, { t: "punct", v: ": " });
      tokens((v as Record<string, unknown>)[k], depth + 1, out, k);
      if (i < keys.length - 1) out.push({ t: "punct", v: "," });
    });
    out.push({ t: "ws", v: `\n${pad}` }, { t: "punct", v: "}" });
  }
}

/** A logged message, pretty-printed: the canonical bytes are what's signed and hashed; this is only a way to read them. */
export function SignedJson({ raw }: { raw: string }) {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return (
      <pre className={s.json}>
        <code>{raw}</code>
      </pre>
    );
  }
  const out: Tok[] = [];
  tokens(parsed, 0, out);
  return (
    <pre className={s.json} tabIndex={0} aria-label="The signed message, pretty-printed">
      <code>
        {out.map((k, i) => (k.t === "ws" ? k.v : <span key={i} className={s[k.t]}>{k.v}</span>))}
      </code>
    </pre>
  );
}
