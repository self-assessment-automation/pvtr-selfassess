# pvtr-selfassess

A [Privateer](https://github.com/privateerproj/pvtr) plugin that
evaluates a project's OpenChain ISO/IEC 5230 and ISO/IEC 18974
self-certification evidence against the checklists expressed as
[Gemara](https://gemara.openssf.org) catalogs. It does not certify
anything or issue a declaration.

## Inputs

| Input | Gemara layer | Source |
| --- | --- | --- |
| Checklist guidance and controls | L1 Guidance Catalog, L2 Control Catalog | Embedded copies of the selfcert kit's catalogs, pinned by digest |
| Reviewers, review age, technical checks per question | L3 Policy | `<output>/gemara-policy.json`, written by the kit |
| Maintainer answers and the files they reviewed | L5 Evaluation Logs, one per reviewer | `<output>/gemara-reviews-<login>.json`, written by the kit |
| Technical check results | L5 Evaluation Log of the L2 catalog of checks | `<output>/gemara-technical-evaluation.json`, written by the kit |
| Project-specific check outcomes and project conditions | L5 Evaluation Log | `<output>/gemara-project-checks.json`, written by the kit |
| Evidence files per question, record fields, record locations | Local supplement | The kit's evidence mapping and `selfcert.json` |

The local supplements cover what a Gemara v1.6.0 Policy cannot state.
They are referenced from the Policy's `mapping-references` and listed in
the kit's [GEMARA-SUPPLEMENTS.md](https://github.com/self-assessment-automation/kit/blob/main/GEMARA-SUPPLEMENTS.md).

## Use

```bash
go install github.com/self-assessment-automation/pvtr-selfassess/cmd/pvtr-selfassess@<commit>
pvtr-selfassess evaluate --root . --out output/pvtr-checklist-evaluation.json
```

`evaluate` runs the steps through the Privateer SDK and writes one Gemara
v1.6.0 Evaluation Log. It corrects three things the SDK writes
differently: the SDK writes a list of logs stamped `v1.5.0`, and takes an
assessment's message from the last step rather than from the step that
decided the result.

It also runs from the Privateer CLI. CI installs pvtr v0.24.3, registers
the plugin in a local `plugins.json` and runs it on the selfcert kit's
minimal example; pvtr reports 0 Passed, 69 Warnings (`Needs Review`) and
writes the SDK's Gemara output:

```yaml
services:
  example:
    plugin: self-assessment-automation/pvtr-selfassess
    policy:
      catalogs: [OPENCHAIN-SELFCERT]
      applicability: [project]
    vars:
      root: /path/to/project
```

Each requirement runs nine rules in order: the maintainer answer, the
technical checks, project-specific checks, an authorized reviewer with a
rationale, review age, reviewed evidence digests, record completeness, the
18-month conformance review date for two questions, and completeness of
the standard for the two affirmations.

## Status

Experimental. The kit's Python evaluator in
[selfcert-example](https://github.com/TakashiNinjouji/selfcert-example)
remains the reference. Its CI runs this plugin at a pinned commit and
compares the 69 results item by item, on the sample project and on the
kit's minimal example. How the four repositories and the Gemara documents fit together is shown in [self-assessment-automation/lab](https://github.com/self-assessment-automation/lab#how-the-repositories-fit-together). The feasibility spike is kept in
[spike/](spike/FINDINGS.md).

## Self-assessment of this repository

This repository uses the [selfcert kit](https://github.com/self-assessment-automation/kit)
on itself. `kit init` added [POLICY.md](POLICY.md),
[compliance/](compliance/) and [selfcert.json](selfcert.json), and the
[selfcert workflow](.github/workflows/selfcert.yml) evaluates them on each
change with the kit and with this plugin. The policy is the kit's
template and has not been adopted: its `TODO:` lines are still open and no
review is recorded, so all 69 items are `Needs Review`. This is the state
in which any project starts.

## Build

```bash
go test ./...
go build ./cmd/pvtr-selfassess
```

## License

Apache-2.0. See [LICENSE](LICENSE).

OpenChain is a trademark of the Linux Foundation. This project is not
affiliated with or endorsed by the OpenChain Project, the Gemara project
or the Privateer project.
