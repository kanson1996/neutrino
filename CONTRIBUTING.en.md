# Contributing

English | [简体中文](CONTRIBUTING.md)

Thank you for helping make neutrino better. This is a self-hosted, single-user tool, so please keep changes small and focused; open an issue explaining the motivation before you start (typos and documentation fixes can go straight to a PR).

## Development environment

- **Go 1.24+**: the version declared in `go.mod` is authoritative.
- **Node 20+**: only needed to build the frontend (esbuild + `web/src`).
- **tmux**: sessions and terminals run inside tmux; integration tests and `make smoke` depend on it.
- **Claude Code CLI**: `claude` must be on `PATH`; automated tests use a fake claude and consume no model quota.

Frontend dependencies are installed with `npm ci`; `make build` / `make web` run it automatically.

## Build and test

For the full commands and explanations, see the [Tests](README.en.md#testing) and [Quick start (local)](README.en.md#quick-start-local) sections of the README; here are just the entry points:

- `make build`: frontend + local binary;
- `make test` / `make test-race` / `make vet`: unit tests, tests with the race detector (including tmux integration tests), static checks;
- `make smoke`: end-to-end smoke test; needs `curl`, `tmux`, and `python3`;
- `npm run build`: verifies only the frontend build.

Before opening a PR, run at least the CI-equivalent checks locally:

```bash
npm ci && npm run build
go vet ./...
go test ./...
```

> `make test-race` and `make smoke` are slower; run them as well for changes involving sessions, tmux, hooks, or daily reports.
>
> `internal/web/dist/` is the committed frontend build output (embedded into the binary); if you change `web/src/`, run `npm run build` and commit the updated output so that `go build` alone also yields the latest frontend.

## Branches and commits

- Branch from `main`; name branches `feat/<topic>` / `fix/<topic>` / `docs/<topic>`.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/zh-hans/v1.0.0/): `feat:`, `fix:`, `docs:` (also `refactor:` / `test:` / `chore:`), consistent with the existing history.
- Keep the subject line in English, imperative, and on one line; when context is needed, explain "why" in the body, following existing commits.
- Keep each PR to one thing; avoid mixing in unrelated formatting or refactoring.

## PR workflow

1. Fork the repository and branch from `main`;
2. Make your changes and run the CI-equivalent checks above;
3. Open a PR and describe clearly:
   - **Motivation**: what problem it solves;
   - **Behavior changes**: user-visible changes, or "no behavior change";
   - **How it was tested**: which commands you ran, what they covered, and on which platform;
4. `.github/workflows/ci.yml` must be green; address review comments with additional commits on the same branch — do not force-push over reviewed history;
5. The maintainer handles merging (squash); please don't merge your own PR.

## Don't commit

- Build artifacts: `dist/`, `bin/`, `node_modules/`, etc. (already in `.gitignore`; check `git status` before committing);
- Any secrets: tokens, passwords, VAPID private keys, `hub.json` / `node.json`, Claude transcripts or logs;
- Large-scale formatting unrelated to the change.

## Platform notes

- **Windows nodes are not supported yet**; hub / node are currently verified only on Linux and macOS (including Apple Silicon).
- For cross-platform changes (paths, processes, signals, PTY, tmux, file permissions), state the **platforms and architectures actually tested** in the PR; if you only tested one platform, say so.
- For changes involving releases, upgrades, or `make dist`, confirm that `neu version` output and cross-compiled artifacts are still correct.

## Security

Please do not open a public issue for vulnerabilities; report them privately per [SECURITY.en.md](SECURITY.en.md). For PRs touching high-risk areas such as authentication, tokens, directory allowlists, or auto-approval, also explain the threat model.
