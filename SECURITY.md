# Security Policy

## Supported versions

Only the latest released version of wsl-notify-send receives security fixes.

## Reporting a vulnerability

Please **do not** open a public issue, discussion or pull request for security problems.

Report them privately through GitHub's private vulnerability reporting: open the
repository's **Security** tab and click **Report a vulnerability**
(https://github.com/dansailer/wsl-notify-send/security/advisories/new). Only the
maintainer can see the report. Please include a description of the issue and its
impact, steps to reproduce, and the `notify-send --version` output.

## Security design

- The Windows backend has no third-party Go dependencies and starts no
  helper process: it calls the WinRT toast API, the registry and UI
  Automation directly through system DLLs (`combase.dll`, `ole32.dll`,
  `oleaut32.dll`, `advapi32.dll`, `user32.dll`), which Windows always loads
  from System32.
- Notification text, the app name and icon paths never become part of a
  command line or script; the toast XML is built in Go with XML special
  characters escaped.
- Registry changes are per user only: the app name registration under
  `HKCU\Software\Classes\AppUserModelId`, which Windows needs to show
  unpackaged apps in the notification centre, and, only with
  `--focus-on-click`, the `wsl-notify-send:` URL protocol under
  `HKCU\Software\Classes\wsl-notify-send`.
- The protocol handler (`--handle-uri`) treats every URI as untrusted: it
  accepts only `wsl-notify-send://focus` with an optional `title` of at most
  256 characters without control characters, and it can only select a
  Windows Terminal tab and focus its window. The title is only compared
  with tab titles; it is never executed or passed on.
- `--skip-if-focused` reads the foreground window's process name and title
  with Win32 calls; nothing is stored or sent anywhere.
- The OpenCode plugins are embedded in the binary. `--install-opencode-plugin`
  and `--install-opencode-v1-plugin`
  write them atomically with mode `0644` and refuse to overwrite a file that
  differs from the bundled plugin unless `--force` is given.
  `--uninstall-opencode-plugin` and `--uninstall-opencode-v1-plugin` remove the
  file only if it matches the bundled plugin.
- Release assets are built in GitHub Actions and carry build provenance
  attestations.
