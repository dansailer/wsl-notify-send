# notify-send for WSL

A `notify-send` drop-in replacement that lets WSL processes show Windows toast
notifications. It accepts the command line of libnotify's `notify-send` and
shows the notification as a Windows toast, so no Linux D-Bus notification
service is needed.

It is built for two uses, and works for any tool that calls `notify-send`:

- **mise dotfile sync alerts.** When a sync conflict pauses syncing, mise runs
  `notify-send` ([mise conflict notifications](https://mise.jdx.dev/history.html#conflict-notifications)).
- **OpenCode alerts.** A bundled OpenCode plugin calls `notify-send` when
  OpenCode waits for your input and when a session finishes.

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

Install the OpenCode plugin (optional):

```bash
notify-send --install-opencode-plugin
```

Then restart OpenCode.

## How it works

`notify-send` in WSL is a small Linux program. It converts WSL icon paths to
Windows paths, adds the default app name when none is given, and starts
`notify-send.exe` through WSL interop. `notify-send.exe` builds the toast XML
and shows it with Windows PowerShell 5.1, which ships with Windows and can call
the Windows toast API. The text, app name and icon path are passed to
PowerShell through environment variables, never on its command line, and XML
characters are escaped.

## Requirements

- WSL2 with interop enabled (the default)
- Windows notifications enabled
- mise 2026.9 or later for mise's notifications
- OpenCode V2 for the OpenCode plugin

## Install from source

```bash
mise install
mise run install-wsl     # builds both binaries and installs them in ~/.local/bin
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

| Command | Effect |
| --- | --- |
| `notify-send --install-opencode-plugin` | Installs the bundled plugin as `wsl-notify-send.js`. Running it again does nothing if the file is already up to date. If the file exists but differs, it stops unless you add `--force`. |
| `notify-send --uninstall-opencode-plugin` | Removes that file, unless it differs from the bundled plugin. |
| `notify-send --print-opencode-plugin` | Prints the bundled plugin to standard output. |

The plugin goes to `$XDG_CONFIG_HOME/opencode/plugins/`, or
`~/.config/opencode/plugins/` when `XDG_CONFIG_HOME` is not set. These options
are long-only and not part of libnotify's interface, so they never collide
with a notification: `notify-send install` still shows a toast titled
"install". They print what they did and exit without showing a toast. Run them
in WSL, where OpenCode runs; `notify-send.exe` rejects them.

The plugin shows a toast for these OpenCode events:

| Event | Toast |
| --- | --- |
| Permission requested | "OpenCode needs permission" with the action and resources (critical) |
| Question or form | "OpenCode needs your input" with the form title (critical) |
| Session finished after being busy | "OpenCode: Session finished" |

It calls `notify-send --app-name opencode`, so `notify-send` must be on the
`PATH` of the OpenCode process. Failures are ignored, so the plugin can never
break OpenCode.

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
| `--install-opencode-plugin`, `--uninstall-opencode-plugin`, `--print-opencode-plugin`, `--force` | Manage the OpenCode plugin (see [OpenCode](#opencode)). |

Combined boolean short options such as `-ep` work as in libnotify. The `--`
separator is supported, so summaries starting with `-` pass through unchanged.
Titles and bodies longer than 1024 characters are shortened with `…`.

## Environment variables

| Variable | Effect |
| --- | --- |
| `WSL_NOTIFY_SEND_EXE` | Path of `notify-send.exe` if it cannot be found automatically. |
| `WSL_NOTIFY_SEND_ICON` | Image used as the default icon; `none` shows no default icon. A WSL path is converted. |
| `WSL_NOTIFY_SEND_DEBUG` | `1` makes the Linux `notify-send` print which backend it starts. |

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
and is embedded in the binary; that file is the only copy.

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
```

For OpenCode, install the plugin, start `opencode`, ask it to run a command
that needs permission, and switch to another window before it asks.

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
