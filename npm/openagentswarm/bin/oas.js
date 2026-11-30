#!/usr/bin/env node
// Runs the oas binary from the platform package npm installed beside this one. The package's npm-shrinkwrap.json
// pins each platform package by version and integrity, so this runs exactly the build the release attested.
"use strict";
const { spawnSync } = require("node:child_process");
const path = require("node:path");

const platforms = { darwin: "darwin", linux: "linux" };
const arches = { x64: "amd64", arm64: "arm64" };
const os = platforms[process.platform];
const arch = arches[process.arch];
if (!os || !arch) {
  console.error(`oas: no build for ${process.platform}/${process.arch}`);
  process.exit(1);
}
const pkg = `@openagentswarm/${os}-${arch}`;
let bin;
try {
  bin = path.join(path.dirname(require.resolve(`${pkg}/package.json`)), "oas");
} catch {
  console.error(`oas: ${pkg} isn't installed; reinstall openagentswarm without --omit=optional`);
  process.exit(1);
}
const res = spawnSync(bin, process.argv.slice(2), { stdio: "inherit" });
if (res.error) {
  console.error(`oas: ${res.error.message}`);
  process.exit(1);
}
process.exit(res.status === null ? 1 : res.status);
