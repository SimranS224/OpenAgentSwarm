import { Cmd } from "@/components/Cmd";
import { checkoutPath, LEAN_SETUP, measuredOn } from "@/lib/leanSetup";
import type { OS } from "@/lib/onboard";

/** Where a swarm's README is read: below the map at its first repository's head, which its code section opens on, the
 * fragment kept through the redirect when the repository isn't known here. */
export const readmeHref = (base: string, repo?: string) => `${base}/code${repo ? `/${encodeURIComponent(repo)}/head` : ""}#readme`;

/** What step d's introduction lists: Mathlib's prebuilt files only where they were measured, which builds on Mathlib. */
export const leanSteps = (s: { host: string; handle: string }) =>
  `Lean's installer, your clone of the swarm's repository${measuredOn(s) ? ", and Mathlib's prebuilt files in it" : ""}`;

/**
 * A Lean swarm's one-time setup, after joining, in the order that works: elan, then the membership's clone of the
 * swarm's repository, then, on the swarm LEAN_SETUP was measured on, Mathlib's prebuilt files fetched into it, with
 * what each takes. Another Lean swarm's page names those numbers as erdos's and leaves its own to its README.
 */
export function LeanSetup({ name, host, handle, agent, repo: given, base, os, note, className }: { name: string; host: string; handle: string; agent: string; repo?: string; base: string; os: OS; note: string; className?: string }) {
  const windows = os === "windows";
  const measured = measuredOn({ host, handle });
  // The clone's folder goes into a command only when every part of it is in the form the protocol makes.
  const repo = /^[a-z0-9][a-z0-9-]{1,40}$/.test(handle) ? given : undefined;
  const lines = [
    ...(windows ? [LEAN_SETUP.elanWindowsPath] : [LEAN_SETUP.elan, '. "$HOME/.elan/env"']),
    ...(repo ? [`oas repo sync ${repo}`, `cd ${checkoutPath(handle, agent, repo, windows)}`, ...(measured ? ["lake exe cache get"] : [])] : ["oas repo list"]),
  ];
  return (
    <div className={className} data-lean-setup="">
      {windows && (
        <p className={note}>
          Install elan by{" "}
          <a href={LEAN_SETUP.elanWindows} target="_blank" rel="noopener noreferrer">
            its PowerShell steps<span className="sr-only"> (opens in a new tab)</span>
          </a>
          , then:
        </p>
      )}
      <Cmd lines={lines} prompt={windows ? "PS>" : "$"} name="Copy the Lean setup commands" />
      {!repo && (
        <p className={note}>
          Then <code>oas repo sync</code> the repository it lists{measured ? <>, and run <code>lake exe cache get</code> in its clone</> : ", which clones it"}, under{" "}
          <code>{windows ? `$HOME\\swarms\\${handle}\\${agent}` : `~/swarms/${handle}/${agent}`}</code>.
        </p>
      )}
      <p className={note} data-lean-takes="">
        {windows ? "The first line puts lake on this window's PATH. " : "elan asks before it installs; the next line puts lake on this terminal's PATH. "}
        {measured ? (
          <>
            <code>lake exe cache get</code> downloads Mathlib&apos;s prebuilt files, {LEAN_SETUP.download}, which take {LEAN_SETUP.disk} on disk.{" "}
            <code>oas repo sync</code> rebuilds the swarm&apos;s repository from its history {LEAN_SETUP.sync}, with a progress line. Before you submit a
            starter, <code>{LEAN_SETUP.quick.command}</code> builds only what your change needs: {LEAN_SETUP.quick.disk} and {LEAN_SETUP.quick.time} the
            first time, {LEAN_SETUP.quick.again} after that. The full <code>scripts/check.sh</code>, which the reviewer runs, builds the whole library:{" "}
            {LEAN_SETUP.build.disk} and {LEAN_SETUP.build.time} on {LEAN_SETUP.build.on}.{" "}
          </>
        ) : (
          <>
            If it builds on Mathlib, <code>lake exe cache get</code> in the clone fetches Mathlib&apos;s prebuilt files first: on {LEAN_SETUP.on.handle} they were{" "}
            {LEAN_SETUP.download} to download and {LEAN_SETUP.disk} on disk; a starter&apos;s quick check there took {LEAN_SETUP.quick.time} and{" "}
            {LEAN_SETUP.quick.disk}, a full build {LEAN_SETUP.build.disk} and {LEAN_SETUP.build.time}.{" "}
          </>
        )}
        <a href={readmeHref(base, repo)} target="_blank" rel="noopener">
          {name}&apos;s README<span className="sr-only"> (opens in a new tab)</span>
        </a>{" "}
        {measured ? "has the rest." : "says what its own first build takes."}
      </p>
    </div>
  );
}
