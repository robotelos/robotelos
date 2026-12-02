# Robotelos rename and repository README

> Status: IN PROGRESS | 2026-12-01 | The corrected spelling is being applied across source text, documentation, diagrams, package paths, generated contracts, and configuration.

## Scope

Use **Robotelos** for the product and organization, `robotelos` for technical identifiers, and `ROBOTELOS_` for environment variables. Keep the existing tagline, “Engineering purposeful autonomy.” Preserve the website wording and product behavior apart from brand names and required technical identifiers.

Keep the supplied Gopher artwork and existing logo artwork unchanged. Update text in documentation and diagrams. Add the existing Gopher image to the root README and create a separate square image for the GitHub organization avatar. Do not change the remote repository, publish packages, or modify deployed infrastructure. Keep historical database migrations unchanged (two dated exceptions are recorded in `db/AGENTS.md`). The repository is `robotelos/robotelos`. The mascot artwork keeps its look and is now named `robotelos-gopher*`.

## Work plan

- [x] Inspect the repository, current branch, applicable agent instructions, documentation index, and README reference.
- [x] Search the tracked repository for the previous spelling and classify code, docs, diagrams, generated contracts, paths, and visual assets.
- [x] Replace the previous product spelling in current source text, technical identifiers, package paths, documentation, configuration, CI, and diagrams.
- [x] Leave existing logo and Gopher artwork unchanged.
- [x] Rewrite the root README with an overview, current implementation status, local Web UI setup, repository map, development checks, protocol generation, documentation links, naming story, and licensing.
- [x] Add an existing Gopher illustration to the README without editing its artwork.
- [x] Generate a separate square GitHub organization avatar and save it under `design/`.
- [ ] Regenerate generated outputs from source contracts and repair any path or build issues.
- [ ] Search again for any former brand spelling and classify intentional occurrences in historical migrations and unchanged logo artwork.
- [ ] Run relevant builds, tests, lint, generation checks, documentation build, and browser validation.
- [ ] Review the complete staged diff, commit, update the existing PR, and merge only after the PR is conflict free and checks pass.

## Review notes

The avatar is a 512 by 512 PNG export of the website's full `logo-symbol-dark.svg` mark on the site midnight background. It keeps the detailed concentric target used by the header logo, leaves the source logo file unchanged, and is about 20 KB. The README uses the existing welcome Gopher illustration at `design/robotelos/mascot-source/welcome.png`.

The repository is hosted at `robotelos/robotelos`.
