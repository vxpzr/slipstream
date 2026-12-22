# Changelog

What changed in each version of Slipstream, newest first.

## 0.1.2 (not released yet)

- **Let Claude and other AI apps help.** They can connect to Slipstream to read your changes, history and builds, and to commit, merge, resolve conflicts, tidy commits, push, handle pull requests and run failed builds again. It's off until you turn it on in **Settings** > **AI apps**. That one click adds Slipstream to Claude Code, Claude Desktop, Cursor and VS Code, and it opens by itself when they need it. Slipstream asks you before anything changes.
- **Find what broke it.** Tell Slipstream when things still worked, and it finds the commit that caused the problem. It takes you to a commit half way, you say whether it works there, and each answer rules out half of what's left. You can take back a wrong answer, and revert the culprit at the end.
- **Search your history.** Press `Ctrl` `F` (`⌘` `F` on a Mac) to find commits on any branch by message, person, file name or commit ID, or by the code they added or removed. It opens the right file and marks the line.
- **See what changed in a picture.** Images show before and after, side by side, with a slider, or by fading between them. It works with Git LFS too.
- **Start new repositories and publish them.** Make a new one, or turn a folder you already have into one. Then **Publish** puts it on GitHub, private unless you say otherwise.
- **Problems it can fix for you.** If Git is missing, doesn't know your name, or needs Apple's Xcode licence accepted, Slipstream explains it and offers to run the command. You can copy it and run it yourself instead.
- **A branch graph.** History draws your branches as coloured lines, so you can see where they split and joined. A button beside the tabs shows every branch, or only yours.
- **Tidy commits by dragging.** The new **Tidy** tab in History lets you reorder, combine and rename commits you haven't pushed. It checks that everything still fits before it changes anything, so you never end up half way.
- **Watch your builds.** The new **Builds** page shows how GitHub Actions is going, opens the part of the log that went wrong, and can run failed jobs again. A dot in the sidebar shows how your branch is doing, and you're told when a build finishes.
- **See who changed each line.** Click the clock button above a file's changes, then go back through time one commit at a time.
- **More to do with commits and branches.** Right-click a commit to revert it, copy it to another branch, start a branch from it or tag it. Right-click a branch to rename or delete it.
- **Undo almost anything.** The new **Timeline** in History lists your commits, merges, rebases, pulls and branch changes, even ones made in a terminal. Pick one to go back to before it. Deleted branches, discarded changes and deleted stashes can come back too, and your uncommitted work is never overwritten.
- **A check for secrets and huge files.** Slipstream asks before you commit something that looks like a password or key, a file such as `.env`, or a file too big for GitHub. The check happens on your computer, and you can turn it off in Settings.
- **Move the window from more places.** You can now drag it by the top edge while a dialog or the command search is open, on the start screen, and with long branch names. The empty part of the sidebar works too.
- **Updates wait for you.** Slipstream used to restart by itself if an update arrived before you had started working. Now it gets the update ready, shows a **Restart to update** button, and restarts only when you click it.
- If you close Slipstream instead, the update is there the next time you open it, and it tells you so.

## 0.1.1

- **Automatic updates on a Mac.** The app has to be in your Applications folder.

## 0.1.0

- The first release, for Windows and for Macs with Apple Silicon.
