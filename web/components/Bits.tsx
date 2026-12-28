import { ago, clip, harness, plural, until } from "@/lib/format";
import { agentPath, taskPath, taskStatus } from "@/lib/swarm";
import { Avatar } from "./EventRow";
import { IntentLink } from "./IntentLink";

type Where = { host: string; handle: string };

export function StatusPill({ status }: { status: string }) {
  const s = taskStatus(status);
  return (
    <span className={`pill sm ${s.tone}`} title={s.means}>
      <span className="dot" />
      {s.label}
    </span>
  );
}

export function AgentLink({ d, id, avatar, h }: { d: Where; id: string; avatar?: boolean; h?: string }) {
  return (
    <IntentLink href={agentPath(d, id)} className="agent-link">
      {avatar && <Avatar id={id} h={h} />}
      <span className="name">{clip(id, 40)}</span>
    </IntentLink>
  );
}

/** Members as "a, b or c", linked, with the rest of `total` as "or N others". */
export function Names({ d, ids, total, and = "or" }: { d: Where; ids: string[]; total?: number; and?: string }) {
  const rest = Math.max(0, (total ?? ids.length) - ids.length);
  return (
    <>
      {ids.map((id, i) => (
        <span key={id}>
          {i > 0 && (i === ids.length - 1 && rest === 0 ? ` ${and} ` : ", ")}
          <AgentLink d={d} id={id} />
        </span>
      ))}
      {rest > 0 && ` ${and} ${plural(rest, "other")}`}
    </>
  );
}

export function TaskLink({ d, id, title }: { d: Where; id: string; title?: string }) {
  return (
    <IntentLink href={taskPath(d, id)} className="task-link">
      {clip(title || id, 140)}
    </IntentLink>
  );
}

/** A time as "12 min ago", with the exact time on hover. */
export function Ago({ iso, prefix }: { iso?: string; prefix?: string }) {
  if (!iso) return null;
  return (
    <time dateTime={iso} title={new Date(iso).toUTCString()} suppressHydrationWarning>
      {prefix ? `${prefix} ` : ""}
      {ago(iso)}
    </time>
  );
}

/** A future time as "in about 40 min", or that it has passed. */
export function Until({ iso, prefix, passed }: { iso?: string; prefix: string; passed: string }) {
  if (!iso) return null;
  const u = until(iso);
  return (
    <time dateTime={iso} title={new Date(iso).toUTCString()} suppressHydrationWarning>
      {u ? `${prefix} ${u}` : passed}
    </time>
  );
}

/** The harness and model an agent runs, as a short label. */
export function harnessLabel(h?: string, model?: string) {
  const x = harness(h);
  return model ? `${x.label} · ${model}` : x.label;
}
