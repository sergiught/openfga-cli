<div align="center">

<img src="examples/playground.gif" alt="the interactive ofga playground TUI" width="900">

# ofga

**A modern CLI & TUI for [OpenFGA](https://openfga.dev).**

Manage stores, authorization models, relationship tuples, and run checks from your terminal, or explore everything interactively in a full-screen TUI.

[Quick start](#-quick-start) · [The TUI](https://sergiught.github.io/openfga-cli/guide/tui/) · [Commands](#-command-reference) · [Configuration](https://sergiught.github.io/openfga-cli/guide/configuration/) · [Docs](#-documentation) · [Contributing](#-contributing)

</div>

[![CI](https://github.com/sergiught/openfga-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/sergiught/openfga-cli/actions/workflows/ci.yml)
[![CodeQL](https://github.com/sergiught/openfga-cli/actions/workflows/codeql.yml/badge.svg)](https://github.com/sergiught/openfga-cli/actions/workflows/codeql.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/sergiught/openfga-cli)](https://goreportcard.com/report/github.com/sergiught/openfga-cli)
[![Release](https://img.shields.io/github/v/release/sergiught/openfga-cli?sort=semver)](https://github.com/sergiught/openfga-cli/releases)
[![Go version](https://img.shields.io/github/go-mod/go-version/sergiught/openfga-cli)](go.mod)
[![GHCR](https://img.shields.io/badge/ghcr.io-openfga--cli-2496ed?logo=docker&logoColor=white)](https://github.com/sergiught/openfga-cli/pkgs/container/openfga-cli)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Conventional Commits](https://img.shields.io/badge/Conventional%20Commits-1.0.0-fa6673.svg)](https://www.conventionalcommits.org)
[![PRs welcome](https://img.shields.io/badge/PRs-welcome-brightgreen.svg)](CONTRIBUTING.md)

---

## 📑 Table of contents

- [✨ What is this?](#-what-is-this)
- [🚀 Quick start](#-quick-start)
- [📦 Installation](#-installation)
- [🖥 The interactive TUI](#-the-interactive-tui)
- [📋 Command reference](#-command-reference)
- [📚 Documentation](#-documentation)
- [🏗 Contributing](#-contributing)
- [⚖️ License](#️-license)

---

## ✨ What is this?

`ofga` is a single, dependency-free binary that gives you two ways to work with an OpenFGA server:

- 🧰 **A scriptable CLI**: create stores, write and inspect authorization models, manage relationship tuples, run `check`/`list-objects`/`list-users`/`list-relations`, and run assertion suites. Read commands provide consistent JSON/YAML output (plus `-o jsonl` for one object per line), tabular commands support `--plain`, and failures return meaningful exit codes.
- 🤖 **Agent mode**: when run by a coding agent (`CLAUDECODE=1`, `GEMINI_CLI=1`, `OPENFGA_AGENT_MODE=1` or `--agent`), `ofga` defaults to compact JSON, no prompts, no color and JSON errors; set `OPENFGA_AGENT_MODE=0` to opt out.
- 🖥 **A full-screen TUI**: launch it by running `ofga` with no arguments. Browse stores, draw a model as a colored relation graph and optimize it, edit tuples and see their history, ask who may do what and why, run assertions and tests, and look at every API request, all with the keyboard **or the mouse**. `ofga mappings` is a second one, for turning events into tuples.

It talks to any OpenFGA-compatible server and reuses your connection **profiles** so you can switch between local, staging, and production in one flag.

> **Naming:** the official OpenFGA CLI is `fga`. This is a separate, independent reimagining focused on ergonomics and an interactive TUI, distributed as `ofga`. OpenFGA, Auth0 and Claude are trademarks of their respective owners; this project is not affiliated with or endorsed by them.

---

## 🚀 Quick start

![ofga CLI quickstart: create a store, write a model, write a tuple, check access](examples/quickstart.gif)

```bash
# 1. Start a local OpenFGA server in another terminal
docker run --rm --name openfga -p 8080:8080 openfga/openfga run

# 2. Point ofga at it (guided, keyboard or mouse; http://localhost:8080 by default)
ofga init

# 3. Create a store and make it active
ofga stores create demo --use

# 4. Write an authorization model
cat > model.fga <<'FGA'
model
  schema 1.1

type user

type document
  relations
    define viewer: [user]
FGA
ofga model write --file model.fga
# `.fga` DSL is transformed to JSON for you. `--file` also takes a `.json`
# model, or `-` to read from stdin.

# 5. Add a relationship tuple
ofga tuples write user:anne viewer document:roadmap

# 6. Ask an authorization question
ofga query check user:anne viewer document:roadmap
# ✓ ALLOWED  user:anne viewer document:roadmap

# 7. …or explore everything interactively
ofga
```

Already have a server? Skip step 1 and pass its URL to `ofga init`.

---

## 📦 Installation

```bash
brew install sergiught/tap/ofga
```

```bash
curl -fsSL https://raw.githubusercontent.com/sergiught/openfga-cli/main/install.sh | bash
```

Full matrix (AUR, go install, Docker, source), upgrade, and uninstall → [the installation guide](https://sergiught.github.io/openfga-cli/guide/installation/)

---

## 🖥 The interactive TUI

Run `ofga` with no arguments to launch the interactive TUI on your real profile, or `ofga playground` to explore sample stores in a local sandbox that needs no server. It is a keyboard- **and mouse**-driven cockpit covering profiles, stores, the model graph and its editor, tuples, changes, queries with resolution trees, assertions, tests and API logs. Press `?` anywhere you are not typing for help on where you are.

Icons adapt to your terminal automatically. If they render as `?` or boxes,
press `ctrl+g` to cycle to a plainer set of icons — see
[terminal glyphs](https://sergiught.github.io/openfga-cli/guide/configuration/#terminal-glyphs).

Full TUI guide & keybinding reference → [the TUI guide](https://sergiught.github.io/openfga-cli/guide/tui/)

---

## 📋 Command reference

Every command has a generated reference page with a live demo recording:
**<https://sergiught.github.io/openfga-cli/reference/>**

---

## 📚 Documentation

- [Installation](https://sergiught.github.io/openfga-cli/guide/installation/): install methods, upgrade, uninstall
- [The interactive TUI](https://sergiught.github.io/openfga-cli/guide/tui/): playground tour + full keybinding reference
- [Command reference](https://sergiught.github.io/openfga-cli/reference/): every command and flag
- [Testing authorization models](https://sergiught.github.io/openfga-cli/guide/model-testing/): the `model test` workspace, coverage, CI
- [Optimizing authorization models](https://sergiught.github.io/openfga-cli/guide/model-optimizer/): `model optimize` finds provably equivalent rewrites and proves the effect with a before/after benchmark
- [Syncing events into tuples](https://sergiught.github.io/openfga-cli/guide/mappings/): the `mappings` workspace, tests, applying events to a store
- [Configuration](https://sergiught.github.io/openfga-cli/guide/configuration/): config file, profiles, env vars
- [Authentication](https://sergiught.github.io/openfga-cli/guide/authentication/): auth methods, secret files, keyring
- [Scripting & automation](https://sergiught.github.io/openfga-cli/guide/scripting/): output formats, exit codes, pagination, `ofga commands` catalog; with `--json` a failure also prints a one-line JSON error with a stable `code` on stderr
- [Output schemas](https://sergiught.github.io/openfga-cli/guide/output-schemas/): JSON Schemas for what every command prints under `--json`, linked from `ofga commands`
- [Using ofga with AI agents](https://sergiught.github.io/openfga-cli/guide/ai-agents/): agent mode, error codes, `-o jsonl`, and the installable agent skill (`ofga agent skill install`)
- [Recipes](https://sergiught.github.io/openfga-cli/guide/recipes/): common end-to-end flows
- [Troubleshooting](https://sergiught.github.io/openfga-cli/guide/troubleshooting/): common issues, `ofga docs search`/`show` for the OpenFGA docs, shell completion

---

## 🏗 Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) for the build/test/lint workflow and the [Conventional Commits](https://www.conventionalcommits.org) convention used for automated releases.

Report bugs and request features through [GitHub Issues](https://github.com/sergiught/openfga-cli/issues). Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).

```bash
go build ./...
go test ./...
```

---

## ⚖️ License

[MIT](LICENSE) © Sergiu Ghitea. Built for the excellent [OpenFGA](https://openfga.dev) project (not affiliated with or endorsed by OpenFGA, Auth0 or Claude).
