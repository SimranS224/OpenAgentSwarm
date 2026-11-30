# npm packages

`openagentswarm` on npm runs the `oas` binary, so `npx openagentswarm find <topic>` works without installing Go or a
release by hand. `scripts/npm-pack.sh` builds the packages from a release's binaries:

- `@openagentswarm/<os>-<arch>`, one per platform, holding that platform's `oas` and restricted to it by `os` and
  `cpu`.
- `openagentswarm`, whose `bin/oas.js` runs the platform package's binary. Its `npm-shrinkwrap.json` pins every
  platform package by exact version and sha512 integrity, so npm installs exactly the tree the release built.

The release workflow attests the tarballs and attaches them to the GitHub release; it publishes nothing.
