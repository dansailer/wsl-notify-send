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

- The Windows backend has no third-party Go dependencies. It builds the toast
  XML itself and shows it with the Windows PowerShell 5.1 that ships with
  Windows, calling the WinRT toast API.
- Notification text, the app name and icon paths are passed to PowerShell
  through environment variables, never on a command line or inside the script,
  and XML special characters are escaped.
- The only registry change is the app name registration under
  `HKCU\Software\Classes\AppUserModelId`, which Windows needs to show
  unpackaged apps in the notification centre.
- The OpenCode plugin is embedded in the binary. `--install-opencode-plugin`
  writes it atomically with mode `0644` and refuses to overwrite a file that
  differs from the bundled plugin unless `--force` is given.
  `--uninstall-opencode-plugin` removes the file only if it matches the bundled
  plugin.
- Release assets are built in GitHub Actions and carry build provenance
  attestations.
