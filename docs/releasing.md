# Releasing

1. In `CHANGELOG.md`, replace `Unreleased` in the section of the new version with
   today's date, for example `## [0.1.0] - 2026-01-31`. The build fails without a
   date. Merge the change.
2. Wait until CI has passed on `main`.
3. Tag that commit and push the tag:

   ```bash
   git switch main
   git pull
   git tag -a v0.1.0 -m "v0.1.0"
   git push origin v0.1.0
   ```

4. The `Release` workflow runs the tests, builds the archives for Linux, macOS and
   Windows, and creates a **draft** release with the section from the changelog.
5. Open the draft on GitHub, check the notes and files, and publish it.

Versions with a suffix, such as `v0.2.0-beta.1`, are marked as pre-releases.

To try the build without releasing anything, run
`scripts/release/build.sh v0.1.0`. The archives are written to `release/`, which
Git ignores. Archives built on Windows lack the executable flag of the programs, so
publish only those built by the workflow.
