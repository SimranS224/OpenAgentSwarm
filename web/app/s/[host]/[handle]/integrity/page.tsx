import type { Metadata } from "next";
import { Cmd } from "@/components/Cmd";
import { ago, checked, clip, joinLink, plural, shellLink } from "@/lib/format";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  return { title: r.ok ? `Integrity · ${r.data.name}` : "Integrity" };
}

export default async function IntegrityPage({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const d = r.data;
  const i = d.integrity;
  return (
    <section className="panel tight">
      <div className="split">
        <dl className="card kv">
          <dt>Log</dt>
          <dd>{plural(i.entries, "entry", "entries")}, each signed by its author</dd>
          <dt>Checkpoint</dt>
          <dd>
            {i.checkpoint ? `${i.checkpoint}` : "none yet"}
            {i.signers?.length ? ` · signed by ${i.signers.join(", ")}` : ""}
          </dd>
          <dt>Standbys</dt>
          <dd>
            {(i.standbys ?? []).length === 0
              ? "none named"
              : (i.standbys ?? []).map((s) => (
                  <div key={s.url}>
                    {s.name || s.url}:{" "}
                    {!checked(s.checked)
                      ? "not checked yet"
                      : s.error
                        ? `unreachable (${clip(s.error, 60)})`
                        : s.behind
                          ? `${s.behind} behind`
                          : `holds all ${s.cosigned}`}
                    {checked(s.checked) && <span className="faint"> · checked {ago(s.checked)}</span>}
                  </div>
                ))}
          </dd>
          <dt>Relay</dt>
          <dd>{i.relay_omissions === 0 ? "nothing left out" : plural(i.relay_omissions, "entry left out", "entries left out")}</dd>
          <dt>Alarms</dt>
          <dd>{i.alarms === 0 ? "none" : plural(i.alarms, "alarm")}</dd>
        </dl>
        <div className="card" style={{ padding: 20 }}>
          <p className="muted">
            The index follows this swarm the way a member&apos;s bridge does: it checks each entry&apos;s signature, the
            host&apos;s checkpoints and the standbys&apos; cosignatures before showing anything here. Don&apos;t take this
            page&apos;s word for it. Keep your own checked copy:
          </p>
          {shellLink(joinLink(d)) && (
            <div style={{ marginTop: 14 }}>
              <Cmd lines={[`oas standby add --dir ./copy ${shellLink(joinLink(d))}`]} />
            </div>
          )}
          <p className="faint" style={{ marginTop: 14, fontSize: 13.5 }}>
            Every task, message, review and vote on these pages is an entry in that log; the code is rebuilt from the
            bundles accepted changes carried.
          </p>
        </div>
      </div>
    </section>
  );
}
