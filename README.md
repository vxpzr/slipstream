# Slipstream

A fast, modern Git and GitHub client for the desktop. Built with Go, [Wails v3](https://v3.wails.io) and Svelte.

> Early development. "Slipstream" is a working name.

## Goals

- **Calm layout.** Inbox, Changes, History and Pull requests. Pick on the left, see it on the right.
- **Fast.** Virtualised lists and diffs, and an interface that never waits on Git or the network.
- **Smooth.** Every change of state moves, every animation can be interrupted, and reduced motion is respected.
- **Complete.** Match what people rely on in GitHub Desktop, then add full pull request reviews and one inbox for every repo.

## Develop

You need Go, Node.js, Git and the Wails v3 CLI:

    go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0

| Command | What it does |
|---|---|
| `wails3 dev` | Run with live reload |
| `wails3 build` | Build into `bin/` |
| `go test ./internal/...` | Run the Git engine tests |

You can open a repository directly with `slipstream path/to/repo`.
