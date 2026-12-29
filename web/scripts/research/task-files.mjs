/** Bounded task and evidence reads. No symlinks, commands or dynamic code from submissions. */
import { lstatSync, readFileSync, readdirSync, realpathSync } from "node:fs";
import { relative, resolve, sep } from "node:path";
import { createHash } from "node:crypto";

export function readTaskFiles(root) {
  const files = [];
  let total = 0;
  function visit(path, depth) {
    if (depth > 24) throw new Error("Task directory is nested too deeply.");
    const stat = lstatSync(path);
    if (stat.isSymbolicLink()) throw new Error("Task symlinks are not supported.");
    if (stat.isDirectory()) {
      for (const name of readdirSync(path).sort()) visit(resolve(path, name), depth + 1);
    } else if (stat.isFile()) {
      total += stat.size;
      if (total > 20_000_000 || files.length >= 512) throw new Error("Task exceeds 512 files or 20 MB.");
      files.push({ path: relative(root, path).split(sep).join("/"), bytes: new Uint8Array(readFileSync(path)) });
    } else throw new Error("Only regular files and directories are supported.");
  }
  visit(root, 0);
  return files;
}

export function readJSON(path) {
  const stat = lstatSync(path);
  if (!stat.isFile() || stat.isSymbolicLink()) throw new Error("JSON must be a regular file, not a symlink.");
  if (stat.size > 1_000_000) throw new Error("JSON exceeds 1 MB.");
  try { return JSON.parse(readFileSync(path, "utf8")); } catch { throw new Error("Invalid JSON document."); }
}

export function verifyArtifact(root, artifact) {
  const path = resolve(realpathSync(root), artifact.path);
  const real = realpathSync(path);
  if (!real.startsWith(realpathSync(root) + sep) || real !== path || !lstatSync(real).isFile()) throw new Error(`Unsafe or symlinked artifact: ${artifact.path}`);
  if (lstatSync(real).size > 20_000_000) throw new Error(`Artifact exceeds 20 MB: ${artifact.path}`);
  const bytes = readFileSync(real);
  if (createHash("sha256").update(bytes).digest("hex") !== artifact.sha256) throw new Error(`Artifact digest mismatch: ${artifact.path}`);
  return bytes;
}
