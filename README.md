# notify-send for WSL

A `notify-send` drop-in replacement that lets WSL processes show Windows toast
notifications. It accepts the command line of libnotify's `notify-send` and
shows the notification as a Windows toast, so no Linux D-Bus notification
service is needed.

It is built for two uses, and works for any tool that calls `notify-send`:

- **mise dotfile sync alerts.** When a sync conflict pauses syncing, mise runs
  `notify-send` ([mise conflict notifications](https://mise.jdx.dev/history.html#conflict-notifications)).
- **OpenCode alerts.** A bundled OpenCode plugin (V2 or v1) calls `notify-send` when
  OpenCode waits for your input and when a task finishes, with the step it
  completed.

In Windows Terminal it can skip toasts for the tab you are looking at and
bring that tab back when you click a toast (see [Windows Terminal](#windows-terminal)).

## Quick start

Install the latest release with mise into WSL:

```bash
mise use -g github:dansailer/wsl-notify-send
```

The release contains the Linux `notify-send` and its Windows companion
`notify-send.exe` side by side, so nothing else needs to be configured.

Check that it works:

```bash
command -v notify-send   # must not be /usr/bin/notify-send
notify-send "Hello" "From WSL"
mise dot notify          # mise's test notification
```

If a distribution package installed the real `notify-send`, make sure this one
comes first in `PATH`, for example `export PATH="$HOME/.local/bin:$PATH"`.

Install the OpenCode plugin (optional), for OpenCode V2 or v1:

```bash
notify-send --install-opencode-plugin      # OpenCode V2
notify-send --install-opencode-v1-plugin   # OpenCode v1
```

Then restart OpenCode.

## How it works

`notify-send` in WSL is a small Linux program. It converts WSL icon paths to
Windows paths, adds the default app name when none is given, and starts
`notify-send.exe` through WSL interop. `notify-send.exe` builds the toast XML,
escaping XML characters, and shows it by calling the Windows toast API (WinRT)
directly, so no PowerShell or other helper process starts and a toast appears
in milliseconds. The Linux `notify-send` adds the
`WSL_NOTIFY_SEND_*` variables that are set to `WSLENV`, so they reach
`notify-send.exe`.

## Requirements

- WSL2 with interop enabled (the default)
- Windows notifications enabled
- mise 2026.9 or later for mise's notifications
- OpenCode V2 or v1 for the OpenCode plugins

## Install from source

```bash
mise install
mise run build-linux
mise run build-windows
install -D -m 0755 notify-send notify-send.exe -t ~/.local/bin
```

If `notify-send.exe` is not next to `notify-send` and not on the Windows `PATH`
imported into WSL, set its path:

```bash
export WSL_NOTIFY_SEND_EXE=/mnt/c/Tools/notify-send.exe
```

## mise

mise looks up `notify-send` in `PATH`; nothing else needs to be configured.
Notifications are on by default and can be turned off with
`mise settings set history.notify false`. mise passes its own logo as the
icon, so mise alerts show the mise logo.

## OpenCode

OpenCode's own attention notifications are terminal escape sequences (OSC 777
in Windows Terminal). Windows Terminal shows those only from version 1.26 and
only with `compatibility.allowOSC777` enabled, and other terminals may not show
them at all. The plugin calls `notify-send` instead, so the alerts become
Windows toasts regardless of the terminal.

There is one plugin for OpenCode V2 and one for OpenCode v1. Install only the
one for the version you run:

| OpenCode V2 | OpenCode v1 | Effect |
| --- | --- | --- |
| `--install-opencode-plugin` | `--install-opencode-v1-plugin` | Installs the bundled plugin as `wsl-notify-send.js`. Running it again does nothing if the file is already up to date. If the file exists but differs, it stops unless you add `--force`. |
| `--uninstall-opencode-plugin` | `--uninstall-opencode-v1-plugin` | Removes that file, unless it differs from the bundled plugin. |
| `--print-opencode-plugin` | `--print-opencode-v1-plugin` | Prints the bundled plugin to standard output. |

The V2 plugin goes to `$XDG_CONFIG_HOME/opencode/plugins/`, the v1 plugin to
`$XDG_CONFIG_HOME/opencode/plugin/` (or `~/.config/opencode/...` when
`XDG_CONFIG_HOME` is not set). OpenCode loads both directories, so remove the
other plugin if you switch versions. Installing either bundled plugin warns
when the other bundled plugin is also installed; use the matching
`--uninstall-opencode[-v1]-plugin` option to remove it. These options are
long-only and not part of libnotify's interface, so they never collide with a
notification:
`notify-send install` still shows a toast titled "install". They print what
they did and exit without showing a toast. Run them in WSL, where OpenCode
runs; `notify-send.exe` rejects them.

Both plugins show a toast only when you are needed:

| When | Toast |
| --- | --- |
| Permission requested (`permission.asked`) | "OpenCode needs permission" with the request (critical) |
| Question asked (V2: `form.created`, v1: `question.asked`) | "OpenCode needs your input" with the question (critical) |
| Task finished (V2: `session.execution.succeeded`, v1: `session.status` idle) | "OpenCode finished: *session title*" with the first line of OpenCode's last reply and the last completed step, such as `Last step: bash: Run unit tests` or `Last step: Completed: Write docs` (from the todo list) |
| Task failed (V2: `session.execution.failed`, v1: the assistant message ended with an error) | "OpenCode failed: *session title*" with the error (critical) |

Subagent sessions, interrupted or aborted tasks and every intermediate step
stay silent. OpenCode V2 declares `session.idle` and `session.status` but does
not emit them ([anomalyco/opencode#55358](https://github.com/anomalyco/opencode/issues/55358)),
so the V2 plugin uses the `session.execution.*` events.

The plugins call `notify-send --app-name opencode`, so `notify-send` must be on
the `PATH` of the OpenCode process. Failures are ignored, so a plugin can
never break OpenCode.

In Windows Terminal (`WT_SESSION` is set), the plugins also:

- set the tab title to `opencode · <project> [<tag>]`, where `<tag>` is the
  first 8 characters of `WT_SESSION`, which is unique for each tab;
- pass `--skip-if-focused --focus-on-click --match-title <tag>`, so there
  is no toast while you look at that tab, and a click brings it back.

OpenCode sets the tab title itself by default. To keep the plugin's title,
turn that off:

- OpenCode V2: set `"terminal": { "title": false }` in `~/.config/opencode/cli.json`.
- OpenCode v1: start it with `OPENCODE_DISABLE_TERMINAL_TITLE=1`, or run the
  "Disable terminal title" command once.
- Windows Terminal: in your WSL profile, set Terminal Emulation >
  Suppress title changes to Off, so the tab shows the plugin's title.
  The install options print this reminder.

If you keep OpenCode's title, toasts are still shown; they just are not
skipped for the focused tab. Outside Windows Terminal, or over SSH, the
plugins set no title and pass none of these options.

| Variable | Effect |
| --- | --- |
| `WSL_NOTIFY_SEND_OPENCODE_TITLE` | Tab title template with `{project}` and `{tag}` (default `opencode · {project} [{tag}]`). Without `{tag}`, the whole title is matched. `off` leaves the title alone and drops `--match-title`. |
| `WSL_NOTIFY_SEND_OPENCODE_SKIP_IF_FOCUSED` | `0` always shows the toast. |
| `WSL_NOTIFY_SEND_OPENCODE_FOCUS_ON_CLICK` | `0` makes clicks do nothing. |

## Windows Terminal

Three options, all off by default, make toasts aware of Windows Terminal:

| Option | Variable | Behaviour |
| --- | --- | --- |
| `--skip-if-focused` | `WSL_NOTIFY_SEND_SKIP_IF_FOCUSED=1` | No toast while a Windows Terminal window is the foreground window. Another application or terminal in the foreground never suppresses a toast. |
| `--match-title=TEXT` | `WSL_NOTIFY_SEND_MATCH_TITLE=TEXT` | Narrows both other options to the tab whose title contains `TEXT` (ignoring case). Alone it does nothing. |
| `--focus-on-click` | `WSL_NOTIFY_SEND_FOCUS_ON_CLICK=1` | Clicking the toast restores and focuses Windows Terminal, and selects the matching tab. |

Command-line options win over the variables. A skipped toast exits with `0`;
set `WSL_NOTIFY_SEND_DEBUG=1` to see why it was skipped.

**How the focus check works.** Windows Terminal titles its window after the
selected tab. `notify-send.exe` asks Windows for the foreground window, its
process and its title, and skips the toast only when the process is
`WindowsTerminal.exe` and the title matches. It checks keyboard focus, so a
terminal visible on another screen while you type elsewhere still gets a toast.

**Tab matching for your own commands.** Put the same tag in your shell's tab
title, for example in `~/.bashrc`:

```bash
if [[ -n "${WT_SESSION:-}" ]]; then
  export WSL_NOTIFY_SEND_MATCH_TITLE="${WT_SESSION:0:8}"
  PROMPT_COMMAND='printf "\e]2;%s [%s]\a" "${PWD##*/}" "$WSL_NOTIFY_SEND_MATCH_TITLE"'"${PROMPT_COMMAND:+;$PROMPT_COMMAND}"
fi
```

Then `WSL_NOTIFY_SEND_SKIP_IF_FOCUSED=1 mise ...` alerts are skipped only
while that tab is selected.

**Click-to-focus.** `--focus-on-click` registers a per-user URL protocol,
`wsl-notify-send:`, under `HKCU\Software\Classes\wsl-notify-send` (no admin
rights; it is rewritten only when the path of `notify-send.exe` changes) and
gives the toast the launch URI `wsl-notify-send://focus?title=<match title>`.
A click runs `notify-send.exe --handle-uri <uri>` through
`conhost.exe --headless`, so no console window opens. When the tab is already
the selected tab of a Windows Terminal window, it only focuses that window;
otherwise it selects the tab with Windows UI Automation (called natively, in
well under a second), then restores and focuses its window; without a
matching tab it focuses the most recent Windows Terminal window, and without
Windows Terminal it does nothing. The handler accepts only that URI shape and
only focuses Windows Terminal, so other programs opening such a link cannot
make it do anything else. To remove the protocol, delete the registry key.

The handler path is wherever `notify-send.exe` ran from. When it is
installed in `~/.local/bin`, that is inside the WSL file system
(`\\wsl.localhost\<distro>\home\…\.local\bin\notify-send.exe`), so:

- a click while the distro is stopped starts WSL first, which takes a few
  seconds;
- if Windows asks "Do you want to run this file?" on click, copy
  `notify-send.exe` to a Windows folder such as `%LOCALAPPDATA%\wsl-notify-send\`
  and point `WSL_NOTIFY_SEND_EXE` at it (for example
  `/mnt/c/Users/<you>/AppData/Local/wsl-notify-send/notify-send.exe`); the
  next toast re-registers that path;
- with several distros, the protocol points at the `notify-send.exe` that sent
  the most recent `--focus-on-click` toast. Any of them can handle the click.

`conhost.exe --headless` is an undocumented but long-standing conhost switch.
If a console window or Windows Terminal tab ever flashes on click, report it
with your Windows build number.

## Defaults

**App name.** Without `-a`/`--app-name`, the toast is labelled with the WSL
distro name: `WSL_DISTRO_NAME` if set, otherwise `NAME` from `/etc/os-release`,
otherwise `WSL`. The Linux `notify-send` resolves the name and passes it on.
When `notify-send.exe` is called directly without an app name, it uses
`WSL_DISTRO_NAME` if that variable reached it, then `WSL`. Callers that pass
`--app-name`, such as mise, keep theirs.

**Icon.** Without `-i`/`--icon` or `-n`/`--app-icon`, the toast shows a bundled
speech-bubble icon, written once to `%LOCALAPPDATA%\wsl-notify-send\`. An
explicit `-i`/`--icon` always wins.

## Options

The reference interface is libnotify's
[`notify-send`](https://github.com/GNOME/libnotify/blob/main/tools/notify-send.c).

| Option | Behaviour |
| --- | --- |
| `-u`, `--urgency=LEVEL` | `critical` plays the default notification sound; other levels are silent. |
| `-t`, `--expire-time=TIME` | More than 10000 ms uses the long toast duration. |
| `-a`, `--app-name=APP` | App name shown on the toast (default: the distro name). |
| `-i`, `--icon=ICON`, `-n`, `--app-icon=ICON` | Icon file or stock icon name. WSL paths are converted to Windows paths. |
| `-p`, `--print-id`, `--id-fd=FD` | Return a generated notification ID. |
| `-c`, `--category`, `-e`, `--transient`, `-h`, `--hint`, `-r`, `--replace-id`, `-w`, `--wait`, `-A`, `--action`, `--selected-action-fd`, `--activation-token-fd` | Accepted for compatibility; Windows has no equivalent. |
| `-?`, `--help`, `-v`, `--version`, `--debug` | Help, version, backend diagnostics. |
| `--skip-if-focused`, `--match-title=TEXT`, `--focus-on-click` | Windows Terminal integration (see [Windows Terminal](#windows-terminal)). |
| `--install-opencode-plugin`, `--uninstall-opencode-plugin`, `--print-opencode-plugin`, `--force` | Manage the OpenCode V2 plugin (see [OpenCode](#opencode)). |
| `--install-opencode-v1-plugin`, `--uninstall-opencode-v1-plugin`, `--print-opencode-v1-plugin` | Manage the OpenCode v1 plugin (see [OpenCode](#opencode)). |

Combined boolean short options such as `-ep` work as in libnotify. The `--`
separator is supported, so summaries starting with `-` pass through unchanged.
Titles and bodies longer than 1024 characters are shortened with `…`.

## Environment variables

| Variable | Effect |
| --- | --- |
| `WSL_NOTIFY_SEND_EXE` | Path of `notify-send.exe` if it cannot be found automatically. |
| `WSL_NOTIFY_SEND_ICON` | Image used as the default icon; `none` shows no default icon. A WSL path is converted. |
| `WSL_NOTIFY_SEND_SKIP_IF_FOCUSED`, `WSL_NOTIFY_SEND_MATCH_TITLE`, `WSL_NOTIFY_SEND_FOCUS_ON_CLICK` | Defaults for the [Windows Terminal](#windows-terminal) options. An invalid `WSL_NOTIFY_SEND_MATCH_TITLE` (control characters or more than 256 characters) is ignored, with a warning under `WSL_NOTIFY_SEND_DEBUG=1`; an invalid `--match-title` is an error. |
| `WSL_NOTIFY_SEND_DEBUG` | `1` prints which backend starts, why a toast was skipped, and click-handler problems. |

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Installing or removing the OpenCode plugin failed |
| `2` | Invalid command-line arguments (libnotify uses `1` here) |
| `3` | Windows could not show the notification |
| `126` | `notify-send.exe` could not be started |
| `127` | `notify-send.exe` was not found |

## Troubleshooting

- **`windows backend notify-send.exe not found`**: put `notify-send.exe` next
  to `notify-send`, or set `WSL_NOTIFY_SEND_EXE`.
- **No toast appears**: check that Windows notifications and notifications
  from the app are enabled in Windows Settings, and that WSL interop is on
  (`/etc/wsl.conf`). Run with `--debug` to see whether Windows accepted it.
- **mise alerts are missing**: check `command -v notify-send` and
  `mise dot notify`.
- **Toasts never appear while working in Windows Terminal**: that is
  `--skip-if-focused`; add `--match-title` to limit it to one tab, or set
  `WSL_NOTIFY_SEND_DEBUG=1` to see each skip.
- **OpenCode toasts appear for the focused tab**: OpenCode replaced the tab
  title; set `"terminal": { "title": false }` in `~/.config/opencode/cli.json`.
- **OpenCode alerts are missing**: check that the plugin file exists
  (`notify-send --print-opencode-plugin` shows its content), that OpenCode was
  restarted, and that `notify-send` is on OpenCode's `PATH`.

## Development

Tools and tasks are managed with [mise](https://mise.jdx.dev):

```bash
mise install      # installs the pinned tools; Go comes from the toolchain line in go.mod
mise tasks        # lists the tasks
mise run check    # dependencies, lint, shellcheck, jactionlint, govulncheck, builds and tests
```

GitHub Actions workflows are linted with [jactionlint](https://github.com/jdx/jactionlint).
CI runs the same mise tasks. The OpenCode plugin lives in `opencode-plugin.js`
and is embedded in the binary; that file is the only copy. `mise run test-plugin`
tests it with Node's built-in test runner against a fake event stream; Node is
pinned in `mise.toml` for that alone, and no npm packages are used.

Real toasts can only be checked from WSL on Windows:

```bash
mise run build-linux
mise run build-windows
export WSL_NOTIFY_SEND_EXE="$PWD/notify-send.exe"

# mise-style alert
./notify-send --app-name mise --urgency normal -- "mise: sync conflict" "Run mise dot status"

# default icon and default app name (the distro name)
./notify-send "Default icon" "Shown with the bundled icon"

# no icon at all
WSL_NOTIFY_SEND_ICON=none ./notify-send "No icon" "Plain toast"

# critical urgency plays the default sound
./notify-send -u critical "OpenCode needs permission" "bash: npm test"

# characters that are special in XML
./notify-send 'A & B <tag>' 'quotes " and ]]> are fine'

# a summary that looks like a command
./notify-send install

# OpenCode plugin
XDG_CONFIG_HOME="$(mktemp -d)" ./notify-send --install-opencode-plugin

# Windows Terminal: no toast while this tab is focused, one when it is not
printf '\e]2;%s\a' "test [${WT_SESSION:0:8}]"
WSL_NOTIFY_SEND_DEBUG=1 ./notify-send --skip-if-focused --match-title "${WT_SESSION:0:8}" "Skipped" "This tab is focused"
sleep 5; ./notify-send --skip-if-focused --match-title "${WT_SESSION:0:8}" "Shown" "Switch away within 5 s"

# click-to-focus: switch to another tab or minimise, then click the toast
sleep 5; ./notify-send --focus-on-click --match-title "${WT_SESSION:0:8}" "Click me" "Brings this tab back"
```

For click-to-focus, also check that:

- no console window or tab flashes when you click (Windows 11 with Windows
  Terminal as the default terminal is the interesting case);
- the window really comes to the front rather than only flashing in the
  taskbar, including when another application has focus;
- a minimised window is restored with the right tab selected;
- clicking an old toast in the notification centre after closing its tab
  focuses the most recent Windows Terminal window instead.

`mise run test-opencode` simulates OpenCode in the current Windows Terminal
tab without running OpenCode: it builds both binaries, loads the bundled
plugin with fake OpenCode events, and lets it call the fresh `notify-send`
exactly as OpenCode would. The plugin titles the tab, then after a countdown
reports the event; switch to another tab or application before the countdown
ends, and click the toast to come back.

```bash
mise run test-opencode                                  # V2 plugin, task finished, 5 s
mise run test-opencode --plugin v1 --event permission   # v1 plugin, permission request
mise run test-opencode --event failed --delay 10        # events: finished, failed, permission, question
```

Staying on the tab checks the other half: no toast appears. To try the real
thing, install the plugin, start `opencode`, ask it to run a command that
needs permission, and switch to another window before it asks.

## Release

```bash
gh auth login
mise run release 1.2.3
```

The task creates and publishes the `v1.2.3` GitHub release with generated
notes. The release workflow then builds and uploads
`notify-send-linux-x64.tar.gz`, `notify-send-windows-x64.zip` and
`SHA256SUMS`, with build provenance attestations.

## Licence

[MIT](LICENSE) © 2026 Daniel Sailer
