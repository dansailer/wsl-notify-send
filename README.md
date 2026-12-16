# notify-send for WSL

A `notify-send` drop-in replacement that lets WSL processes show Windows toast
notifications. It accepts the command-line interface of `libnotify-bin`'s
`notify-send` and delivers the notification as a Windows toast.

The WSL command is a small Bash wrapper (`bin/notify-send`). It forwards the
request to the Windows `notify-send.exe` backend through WSL interop, so no
Linux D-Bus notification service is needed.

## What it is for

- **mise dotfile sync alerts.** When a sync conflict pauses syncing, mise
  sends a desktop notification. On Linux it runs
  `notify-send --app-name mise --urgency normal [--icon <cache>/notifications/mise.png] -- <title> <body>`
  (see mise's [conflict notifications](https://mise.jdx.dev/history.html#conflict-notifications)
  and its [notifier source](https://github.com/jdx/mise/blob/main/crates/mise-system/src/history/notify.rs)).
  With this wrapper installed as `notify-send`, those alerts appear as Windows toasts.
- **OpenCode alerts.** A small OpenCode plugin (see [OpenCode integration](#opencode-integration))
  calls `notify-send` when OpenCode waits for your input (a permission request or a
  question/form) and when a session finishes.

It targets the `notify-send` command contract in general, not only these tools.

## Requirements

- WSL2 with interop enabled (the default)
- Windows notifications enabled
- mise 2026.9 or later, for mise's notifications

## Dependencies

The Windows backend has **no third-party Go dependencies**. It builds the toast
XML with the Go standard library and shows it with Windows PowerShell 5.1
(`powershell.exe`), which ships with Windows and can call the WinRT toast API.
The previous backend used `git.sr.ht/~jackmordaunt/go-toast` plus
`github.com/go-ole/go-ole` and `golang.org/x/sys`.

The notification text, app name and icon path are passed to PowerShell through
environment variables, never on the command line, and XML characters are escaped.

## Install

Install the latest release into the global mise tool environment:

```bash
mise use -g github:dansailer/wsl-notify-send
```

The Linux release asset contains both the WSL `notify-send` wrapper and its
Windows `notify-send.exe` companion. The wrapper finds the companion in the same
directory, so no separate Windows installation or `WSL_NOTIFY_SEND_EXE` setting
is needed.

Verify:

```bash
command -v notify-send   # should be the wrapper, not /usr/bin/notify-send
mise dot notify          # mise's test notification
```

If a distribution package installed the real `notify-send`, make sure the wrapper
comes first in `PATH`, for example `export PATH="$HOME/.local/bin:$PATH"`.

From a source checkout:

```bash
mise install
mise run build-windows
mise run install-wsl     # copies bin/notify-send to ~/.local/bin
```

If the Windows executable is not next to the wrapper and not on the Windows
`PATH` imported into WSL, set its path:

```bash
export WSL_NOTIFY_SEND_EXE=/mnt/c/Tools/notify-send.exe
```

## mise integration

mise looks up `notify-send` in `PATH`. Nothing else needs to be configured.
Notifications are on by default and can be turned off with
`mise settings set history.notify false`. `mise doctor` and `mise dot status`
report whether notifications are available.

mise passes its own logo as `--icon`, so mise alerts show the mise logo. Calls
without an icon get the default icon below.

## Default app name: the WSL distro name

When no `-a`/`--app-name` is given, the toast is labelled with the WSL distro
name:

1. `WSL_DISTRO_NAME`, if set (WSL sets it in every distro);
2. otherwise `NAME` from `/etc/os-release` (for example `Ubuntu`);
3. otherwise `WSL`.

The wrapper resolves the name on the Linux side and passes it as `--app-name`,
because `notify-send.exe` runs on Windows and cannot read `/etc/os-release`.
When `notify-send.exe` is called directly without an app name, it uses
`WSL_DISTRO_NAME` if that variable reached it, then `WSL`.

Callers that pass `--app-name`, such as mise (`--app-name mise`), keep theirs.

## Default icon

When neither `-i`/`--icon` nor `-n`/`--app-icon` is given, the toast shows the
bundled speech-bubble icon (`assets/speech-bubble.png`), which is embedded in
`notify-send.exe`. It is written once to
`%LOCALAPPDATA%\wsl-notify-send\icon-<hash>.png` so Windows can load it from a
local path.

- `WSL_NOTIFY_SEND_ICON=/path/to/icon.png` uses another image as the default.
  A WSL path is converted to a Windows path by the wrapper.
- `WSL_NOTIFY_SEND_ICON=none` shows no default icon.

An explicit `-i`/`--icon` always wins.

## OpenCode integration

OpenCode's own attention notifications are sent as terminal escape sequences
(OSC 777 in Windows Terminal). Windows Terminal shows those only from version
1.26 and only when `compatibility.allowOSC777` is enabled, and not in other
terminals such as the VS Code terminal. The plugin below instead calls
`notify-send`, so the alerts become Windows toasts regardless of the terminal.

For OpenCode V2 (tested against the V2 plugin API), copy the plugin into the
global plugin directory and restart OpenCode:

```bash
mkdir -p ~/.config/opencode/plugins
cp examples/opencode/wsl-notify-send.js ~/.config/opencode/plugins/
```

The plugin ([examples/opencode/wsl-notify-send.js](examples/opencode/wsl-notify-send.js))
listens to OpenCode events:

| Event | Toast |
| --- | --- |
| `permission.asked` | "OpenCode needs permission" with the action and resources (critical) |
| `form.created` | "OpenCode needs your input" with the form title (critical) |
| `session.status` idle / `session.idle` after the session was busy | "OpenCode: Session finished" |

It calls `notify-send --app-name opencode ...`, so `notify-send` must be on the
`PATH` of the OpenCode process. Failures are ignored so the plugin can never
break OpenCode.

## Development

Tools and tasks are managed with [mise](https://mise.jdx.dev):

```bash
mise install      # installs the pinned tools; Go comes from the toolchain line in go.mod
mise tasks        # lists the tasks
mise run check    # deps, lint, shellcheck, jactionlint, govulncheck, builds, tests, wrapper tests
```

GitHub Actions workflows are linted with [jactionlint](https://github.com/jdx/jactionlint).
CI runs the same mise tasks.

## Manual test on Windows/WSL

Real toasts can only be checked from WSL on Windows:

```bash
mise run build-windows
export WSL_NOTIFY_SEND_EXE="$PWD/notify-send.exe"

# mise-style alert (mise logo passed as icon, or without --icon for the default icon)
./bin/notify-send --app-name mise --urgency normal -- "mise: sync conflict" "Run mise dot status"

# default icon and default app name (distro name)
./bin/notify-send "Default icon" "Shown with the bundled icon"

# no icon at all
WSL_NOTIFY_SEND_ICON=none ./bin/notify-send "No icon" "Plain toast"

# critical urgency plays the default sound
./bin/notify-send -u critical "OpenCode needs permission" "bash: npm test"

# characters that are special in XML
./bin/notify-send 'A & B <tag>' 'quotes " and ]]> are fine'
```

For OpenCode, start `opencode`, ask it to run a command that needs permission,
and switch to another window before it asks.

## Release

Authenticate the GitHub CLI, then run the release task from a clean, pushed branch:

```bash
gh auth login
mise run release 1.2.3
```

The task creates and publishes the `v1.2.3` GitHub release with generated notes.
The release workflow then builds and uploads the platform assets
(`notify-send-linux-x64.tar.gz`, `notify-send-windows-x64.zip`, `SHA256SUMS`).

## Supported interface

The reference interface is `notify-send` from
[`libnotify-bin`](https://packages.debian.org/stable/libnotify-bin)
([`tools/notify-send.c`](https://github.com/GNOME/libnotify/blob/main/tools/notify-send.c)).

```text
Usage: notify-send [OPTION...] <SUMMARY> [BODY]

  -u, --urgency=LEVEL
  -t, --expire-time=TIME
  -a, --app-name=APP_NAME
  -i, --icon=ICON
  -n, --app-icon=ICON
  -c, --category=CATEGORY
  -e, --transient
  -h, --hint=TYPE:NAME:VALUE
  -p, --print-id
      --id-fd=FD
  -r, --replace-id=ID
  -w, --wait
  -A, --action=[NAME=]TEXT
      --selected-action-fd=FD
      --activation-token-fd=FD
  -?, --help
  -v, --version
      --debug
```

- `--app-name`, `--icon`, `--app-icon`, `--urgency` and `--expire-time` are mapped to the Windows toast where Windows has an equivalent. `--urgency critical` plays the default notification sound; other levels are silent. `--expire-time` above 10000 ms uses the long toast duration.
- `--category`, `--transient`, `--hint`, `--replace-id`, `--wait`, `--action`, `--selected-action-fd` and `--activation-token-fd` are accepted so callers do not fail on D-Bus-specific options.
- `--print-id` and `--id-fd` return a generated ID.
- The `--` separator is supported, so summaries starting with `-` pass through unchanged.
- Existing WSL icon paths are converted to Windows paths by the wrapper and staged in the Windows temp directory, because the notification system may not load images from WSL UNC paths.

## Exit codes

- `0`: notification accepted by Windows
- `2`: invalid command-line arguments
- `3`: Windows notification backend failed
- `127`: wrapper could not find `notify-send.exe`
