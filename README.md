<p align="center">
  <img src="build/appicon.png" width="112" alt="Slipstream icon">
</p>

<h1 align="center">Slipstream</h1>

<p align="center">A fast, calm Git app for your desktop.</p>

![Slipstream showing a list of changed files and a diff](docs/screenshot.png)

> **Early version.** Everyday Git, pull requests and the inbox work. See [what's coming next](#what-works).

## Get started

Pick your download from the [latest release](https://github.com/vxpzr/slipstream/releases/latest):

| You have | Download |
|---|---|
| Windows | **Slipstream-Setup.exe** |
| Windows, without installing | **Slipstream-Standalone.exe** |
| A Mac with Apple Silicon (M1 or newer) | **Slipstream-Mac-Apple-Silicon.dmg** |

**On Windows:** open the file. If you don't have [Git](https://git-scm.com/downloads), Slipstream offers to install it. You don't need to be an administrator. Windows may say **"Windows protected your PC"**, because the app isn't signed yet. Click **More info**, then **Run anyway**. You need 64-bit Windows 10 or 11 on an Intel or AMD processor.

**On a Mac:** open the file and drag Slipstream into Applications. The first time you open it, macOS will block it, because the app isn't signed with Apple yet. Go to **System Settings** > **Privacy & Security**, scroll down and click **Open Anyway**. If macOS offers to install its developer tools, say yes, because they include Git. You need macOS 12 or newer.

**Updates:** Slipstream updates itself. It checks GitHub when it opens and gets any new version ready while you work. Then it shows a **Restart to update** button, and never restarts until you click it. On a Mac it needs to be in your Applications folder, and if you have version 0.1.0, download the latest one by hand first. The standalone version only tells you when there's a new version to download. You can check by hand, or turn this off, in **Settings** > **About**. After an update it opens the changelog.

**To remove it:** on Windows, go to **Settings** > **About** and click **Uninstall**. On a Mac, drag it from Applications to the Bin. Your repositories and settings stay.

## How to use it

1. Click **Open repository** and choose a folder that uses Git. If you have none yet, press `Ctrl` `Shift` `O` to clone one from GitHub, or `Ctrl` `N` to start a new one.
2. In **Changes**, tick the files you want to save.
3. Write a short summary and click **Commit**.
4. Click the button in the top right to **Push** your work.

That top right button always shows the next useful step: Fetch, Pull, Push or Publish.

**Start something new:** press `Ctrl` `N`, give it a name and click **Create**. If you open a folder that doesn't use Git yet, Slipstream offers to set it up and leaves your files alone. Click **Publish** in the top right to put it on GitHub. It's private unless you choose **Public**.

**Find anything in your history:** press `Ctrl` `F` and type part of a message, a person, a file name or a commit ID. Choose **Changed lines** to find when some code was added or removed. It looks through every branch.

**Compare pictures:** pick a changed image to see it before and after, side by side, with a slider or by fading between them. For SVG files, the picture button switches between the drawing and its code.

**Commit part of a file:** click a line number, or drag over several, then click **Stage**.

**Throw changes away:** point at a file and click the arrow beside it. Slipstream keeps a copy for 30 days. To get the latest one back, press `Ctrl` `K` and choose **Bring back the last discarded changes**.

**See how branches fit together:** **History** draws them as coloured lines, with your current branch always on the left. Click the branch button beside **Timeline** to switch between your branch and all of them.

**Find what broke it:** press `Ctrl` `Shift` `F` and choose a commit from when things still worked, or right-click one in **History**. Slipstream puts your files back to a commit half way. Run your project, then click **It works** or **It's broken**. Each answer rules out half of what's left, so 1,000 commits take about 10 tests. Your branch doesn't change, you can take back a wrong answer, and at the end you can revert the commit it found.

**Tidy commits before you push:** open **History** > **Tidy**, or press `Ctrl` `Shift` `E`. Drag a commit to move it, or drop it onto another to combine them, and click one to change its message. To take a commit back out of a combined one, click **Take out**. Nothing changes until you click **Save**, your files stay as they are, and you can undo it in the timeline. Moving commits needs Git 2.38 or newer.

**Work with any commit:** right-click a commit in **History**, or click **…** beside its title. You can revert it, copy it to another branch without leaving yours, start a branch from it, or tag it. Right-click a branch in the branch menu to rename or delete it.

**See who changed a line:** click the clock button above a file's changes. Each line shows the commit it came from. Click one, then **Go to before this** to see the file as it was before that commit.

**Watch your builds:** **Builds** shows how GitHub Actions is going for your branch, and tells you when a build passes or fails. It opens the part of the log that went wrong, and you can run failed jobs again from there.

**Undo almost anything:** open **History** > **Timeline**, or press `Ctrl` `Shift` `H`. It lists your commits, merges, rebases, pulls and branch changes, even ones made in a terminal. Pick one and click **Go back to before this**. Changes you haven't committed are never overwritten, and going back can be undone too. It remembers 30 days, and only changes your computer, not GitHub.

**Keep secrets out:** if a commit looks like it holds a password or key, or a file too big for GitHub, Slipstream asks before saving it. The check happens on your computer. It knows the common kinds, so still look for yourself. You can turn it off in **Settings** > **Git and GitHub**.

**Ignore a file:** right-click it in **Changes** to add it to `.gitignore`. You can also ignore every file of its kind, or its whole folder. The warning about secrets has a button for it too.

**Let an AI app help:** open **Settings** > **AI apps** and choose **Look only** or **Ask me first**. Then switch on the apps you want to connect. It finds Claude Code, Claude Desktop, Cursor and VS Code if you have them. For other apps that support MCP, copy the settings under **Set up another app yourself**. If Slipstream is closed when an AI app needs it, it opens. The app can read the repositories in your list, and with **Ask me first** it can also commit, merge and rebase branches, resolve conflicts, revert, copy, stash and tidy commits, push, open, answer and merge pull requests, and run builds again. If it's working in a repository that isn't in your list, Slipstream asks whether to add it. Slipstream shows you each change and waits for your answer. You can tell it to stop asking about changes on your computer, but anything that reaches GitHub always asks. It never hands over your GitHub sign-in, but what an AI app reads goes to the company behind it.

**If something is missing:** Slipstream can fix a few common problems for you, such as Git not being installed. It shows the command first, so you can run it yourself if you'd rather.

**Put changes aside:** press `Ctrl` `Shift` `S` to stash them. They wait at the bottom of **Changes** until you bring them back.

**Combine branches:** press `Ctrl` `Shift` `M`, pick a branch, then choose **Merge** or **Rebase**. If both branches changed the same lines, Slipstream shows the two versions and you click the one to keep. Click both to keep both. **Stop** puts everything back as it was.

**Tidy your list:** right-click a repository on the left to open it in your editor, a terminal or its folder, see it on GitHub, copy its path or remove it. **Remove** only takes it off the list, and its files stay on your computer.

**Change someone else's project:** if you can't push to a repository, Slipstream offers to fork it. Your commits then go to your own copy, and pull requests go to the original. You can also tick **Fork it to my account first** when you clone. To bring in the original's new work, press `Ctrl` `Shift` `M` and pick the branch that starts with `upstream/`.

Committed by mistake? Click **Undo** in the message that pops up after you commit. It only stays for a few seconds, and it works until you push.

### Shortcuts

On a Mac, use `⌘` in place of `Ctrl`.

| Press | To |
|---|---|
| `Ctrl` `K` | Search for any command, branch or repository |
| `Ctrl` `1` to `4` | Switch between Inbox, Changes, History and Pull requests |
| `Ctrl` `5` | Builds |
| `Ctrl` `Shift` `E` | Tidy commits |
| `Ctrl` `Shift` `F` | Find what broke it |
| `Ctrl` `Shift` `H` | Timeline, to undo things |
| `Ctrl` `F` | Search history |
| `Ctrl` `O` | Open a repository |
| `Ctrl` `N` | New repository |
| `Ctrl` `Shift` `O` | Clone a repository |
| `Ctrl` `Shift` `M` | Merge or rebase |
| `Ctrl` `Enter` | Commit, or send a comment |
| `Ctrl` `Shift` `S` | Stash all changes |
| `Ctrl` `Shift` `N` | New pull request |
| `Ctrl` `E` | Open in your code editor |
| `Ctrl` `T` | Open in a terminal |
| `Ctrl` `,` | Settings, where you can see and change every shortcut |
| `↑` `↓` | Move through a list |
| `Space` | Tick or untick the selected file |

## What works

| Ready | Coming next |
|---|---|
| Windows installer | Linux |
| Apple Silicon Macs (new, so expect rough edges) | |
| Automatic updates | |
| View changes and commit them | |
| Code in colour, for more than 50 languages | |
| Commit only the lines you pick | |
| Reorder, combine and rename commits by dragging | |
| Watch builds, read their logs and run them again | |
| See who last changed each line, and go back through time | |
| Undo almost anything from a timeline | |
| A warning before you commit a secret or a huge file | |
| Add files to `.gitignore` with a right-click | |
| Read issues and releases, and reply to issues | |
| Open files in your code editor or a terminal | |
| Stash changes for later | |
| Merge, rebase and fix conflicts | |
| Clone and fork repositories | |
| Create repositories and publish them to GitHub | |
| Search the history of every branch, by message, person, file or code | |
| Find the commit that broke something, step by step | |
| Compare images side by side, with a slider or by fading | |
| Let Claude and other AI apps help, asking you first | |
| Fix setup problems for you, such as a missing Git | |
| Install the tools for building releases | |
| Browse history, with a branch graph | |
| Create and switch branches | |
| Fetch, pull, push and publish | |
| Sign in to GitHub | |
| Create, review and merge pull requests | |
| Comment on single lines of code | |
| One inbox for all your repositories | |
| Settings, with shortcuts you can change | |
| Dark and light themes | |

## Common problems

**`wails3` is not recognised.** Open a new terminal. If that doesn't help, add Go's `bin` folder to your PATH. On Windows it is usually `C:\Users\<you>\go\bin`.

**"Git was not found."** Slipstream offers to install it. You can also do that in **Settings** > **Tools**.

**A private repository won't clone.** On a Mac, sign in to GitHub in Slipstream first. On Windows, Git signs in by itself and may open a window asking you to. In both cases, use an account that can see the repository.

**GitHub refuses a push that changes a workflow file.** On a Mac, sign out in **Settings** > **Account**, sign in again, then push.

## Build it yourself

You need [Git](https://git-scm.com/downloads), [Go](https://go.dev/dl/) 1.26 or newer and [Node.js](https://nodejs.org/) 24 or newer.

```
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
git clone https://github.com/vxpzr/slipstream.git
cd slipstream
wails3 build
```

The app is then in the `bin` folder. On Windows, open `bin\slipstream.exe`.

## For developers

| Command | What it does |
|---|---|
| `wails3 dev` | Runs the app and reloads it as you edit |
| `go test ./...` | Tests all the Go code |
| `wails3 package` | On Windows, builds the installer (needs [NSIS](https://nsis.sourceforge.io)) |
| `wails3 task darwin:package:dmg` | On a Mac, builds the DMG |
| `npm run check` | Checks the interface code (run it in `frontend`) |

| Folder | What's inside |
|---|---|
| `internal/app` | The window, and the services that link the interface to everything else |
| `internal/git` | Everything that talks to Git |
| `internal/github` | Signing in to GitHub and calling its API |
| `internal/agent` | The connector for AI apps |
| `frontend/src` | The interface, written in Svelte |
| `build` | Icons and packaging |

Slipstream is built with [Go](https://go.dev), [Wails](https://v3.wails.io) and [Svelte](https://svelte.dev).

**Making a release:** set the version in `build/config.yml`, run `wails3 task common:update:build-assets`, check what changed, and push. Then open **Releases** in Slipstream, start a release, and build its files there, on a paired computer or on GitHub. The tag is made when you publish. What gets built, and which tools that needs, is in [`.slipstream/release.json`](.slipstream/release.json). Slipstream installs missing tools in **Settings** > **Tools**.

## Licence

Slipstream is free to use, change and share under the [MIT licence](LICENSE).
