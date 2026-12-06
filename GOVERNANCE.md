# Governance

kernelward has one maintainer, Farooq Shaikh (`calghar`). This file states how decisions are made and how the model changes when more maintainers join.

kernelward is a community project. It is not affiliated with or endorsed by Cilium, Tetragon, the CNCF or the Linux Foundation.

## Decisions

Final calls rest with the maintainer. Discussion happens in public, in issues and pull requests, and the maintainer gives the reason for a rejected change in the same thread.

A change to one of the following needs an issue, and the maintainer's agreement, before a patch is written:

- The seven tool names, their arguments and their output formats.
- Config keys, CLI flags, Helm values and the image name.
- The read-only rule: kernelward never calls a Tetragon RPC that writes.
- Authentication and transport code in `internal/server/`.

Any other change can open directly as a pull request. The test and style bar is in [`CONTRIBUTING.md`](CONTRIBUTING.md).

## Compatibility

Releases follow semantic versioning. Before 1.0, the items in the list above stay stable within a minor version, and a breaking change ships only in a new minor version, never in a patch release. From 1.0, a breaking change ships only in a new major version.

## Becoming a maintainer

A contributor with substantive merged changes and reviews over at least six months can be nominated in an issue, by the maintainer or by the contributor. The maintainer adds the person to [`MAINTAINERS.md`](MAINTAINERS.md) and `.github/CODEOWNERS` in a pull request. That pull request stays open for seven days for comment.

A maintainer with no activity for six months moves to an emeritus list in `MAINTAINERS.md`.

## Path to several maintainers

One maintainer is a weak position for a project that others depend on. The aim is a second maintainer from a different organisation, then a third.

With two maintainers, a disagreement is settled by agreement or, failing that, by the original maintainer. With three or more, a simple majority of maintainers settles it.

The project considers a CNCF Sandbox application only when three conditions hold: a second maintainer from another organisation, one public adopter, and written non-objection from the Tetragon maintainers.

## Releases

Only the maintainer cuts a release. A tag `vX.Y.Z` starts the release workflow in `.github/workflows/release.yml`, and the release notes come from the matching `CHANGELOG.md` section.

## Conflicts

A disagreement on a pull request ends with the maintainer's written decision on that request. Conduct reports go through [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md), and vulnerability reports through [`SECURITY.md`](SECURITY.md).
