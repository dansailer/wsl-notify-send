#!/usr/bin/env bash
set -euo pipefail

# The caller's own settings (for example an exported WSL_NOTIFY_SEND_EXE)
# must not change which backend the tests reach.
while IFS= read -r name; do unset "$name"; done < <(compgen -e WSL_NOTIFY_SEND_)

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
launcher="$root_dir/notify-send"
# Run a copy without a companion notify-send.exe next to it, so the build
# output in the repository root does not affect backend lookup.
lonely_dir="$(mktemp -d)"
cp "$launcher" "$lonely_dir/notify-send"
launcher="$lonely_dir/notify-send"
temp_dir="$(mktemp -d)"
trap 'rm -rf "$temp_dir" "$lonely_dir"' EXIT

backend="$temp_dir/notify-send.exe"
record="$temp_dir/args"
fake_bin="$temp_dir/fake-bin"
utility_bin="$temp_dir/utility-bin"
mkdir -p "$fake_bin" "$utility_bin"

printf '%s\n' \
  '#!/usr/bin/env bash' \
  'set -euo pipefail' \
  ': "${LAUNCHER_TEST_RECORD:?}"' \
  'printf "%s\\0" "$@" > "$LAUNCHER_TEST_RECORD"' \
  'exit "${LAUNCHER_TEST_EXIT:-0}"' > "$backend"
chmod +x "$backend"

printf '%s\n' \
  '#!/usr/bin/env bash' \
  'set -euo pipefail' \
  '[[ "${1:-}" == "-w" ]]' \
  'printf "%s\\n" "C:\\converted\\icon.png"' > "$fake_bin/wslpath"
chmod +x "$fake_bin/wslpath"
cp "$backend" "$fake_bin/notify-send.exe"

reset_record() {
	: > "$record"
}

assert_args() {
	local label="$1"
	shift
	local -a actual=()
	mapfile -d '' actual < "$record"
	if [[ "${#actual[@]}" -ne "$#" ]]; then
		printf '%s: got %d arguments, want %d\n' "$label" "${#actual[@]}" "$#" >&2
		printf 'actual: %q\n' "${actual[@]}" >&2
		return 1
	fi

	local index=0 expected
	for expected in "$@"; do
		if [[ "${actual[index]}" != "$expected" ]]; then
			printf '%s: argument %d = %q, want %q\n' "$label" "$index" "${actual[index]}" "$expected" >&2
			return 1
		fi
		((index += 1))
	done
}

run_launcher() {
	reset_record
	LAUNCHER_TEST_RECORD="$record" "$@"
}

# Expected default app name on this machine, computed like notify-send does.
if [[ -n "${WSL_DISTRO_NAME:-}" ]]; then
	default_name="$WSL_DISTRO_NAME"
else
	default_name="$(sed -n 's/^NAME=//p' /etc/os-release 2>/dev/null | head -n 1 | tr -d '
')"
	default_name="${default_name#\"}"
	default_name="${default_name%\"}"
	[[ -n "$default_name" ]] || default_name="WSL"
fi

icon="$temp_dir/icon.png"
printf 'icon' > "$icon"
converted_icon='C:\converted\icon.png'

run_launcher env \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$launcher" \
	--app-name 'app name' --icon "$icon" -- '-summary' 'body with spaces'
assert_args 'explicit backend' \
	--app-name 'app name' --icon "$converted_icon" -- '-summary' 'body with spaces'

run_launcher env \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$launcher" \
	--icon warning Title
assert_args 'stock icon' --app-name "$default_name" --icon warning Title

run_launcher env \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$launcher" \
	-i "$icon" --app-icon="$icon" -n "$icon" -i"$icon" -n"$icon" Title
assert_args 'icon forms' \
	--app-name "$default_name" -i "$converted_icon" --app-icon="$converted_icon" -n "$converted_icon" \
	-i"$converted_icon" -n"$converted_icon" Title

companion_dir="$temp_dir/companion"
mkdir -p "$companion_dir"
cp "$launcher" "$companion_dir/notify-send"
cp "$backend" "$companion_dir/notify-send.exe"
run_launcher env PATH="$fake_bin:$PATH" "$companion_dir/notify-send" Title
assert_args "companion backend" --app-name "$default_name" Title

run_launcher env \
	WSL_NOTIFY_SEND_EXE= \
	PATH="$fake_bin:$PATH" \
	"$launcher" Title
assert_args "PATH fallback" --app-name "$default_name" Title

if LAUNCHER_TEST_RECORD="$record" LAUNCHER_TEST_EXIT=17 \
	env WSL_NOTIFY_SEND_EXE="$backend" PATH="$fake_bin:$PATH" \
	"$launcher" Title; then
	printf 'backend failure was not propagated\n' >&2
	exit 1
else
	status=$?
	if [[ "$status" -ne 17 ]]; then
		printf 'backend exit code = %d, want 17\n' "$status" >&2
		exit 1
	fi
fi

missing_stderr="$temp_dir/missing.stderr"
if env WSL_NOTIFY_SEND_EXE= PATH="$utility_bin" "$launcher" Title 2>"$missing_stderr"; then
	printf 'missing backend unexpectedly succeeded\n' >&2
	exit 1
else
	status=$?
	if [[ "$status" -ne 127 ]] || ! grep -q 'windows backend notify-send.exe not found' "$missing_stderr"; then
		printf 'missing backend status = %d, stderr = %s\n' "$status" "$(<"$missing_stderr")" >&2
		exit 1
	fi
fi

# Default app name: WSL_DISTRO_NAME wins.
run_launcher env \
	WSL_DISTRO_NAME='Ubuntu Test' \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$launcher" Title
assert_args 'default app name from WSL_DISTRO_NAME' --app-name 'Ubuntu Test' Title

# An explicit app name is kept, in every spelling.
for form in '--app-name custom' '-a custom' '--app-name=custom' '-acustom'; do
	# shellcheck disable=SC2086
	run_launcher env \
		WSL_DISTRO_NAME='Ubuntu Test' \
		WSL_NOTIFY_SEND_EXE="$backend" \
		PATH="$fake_bin:$PATH" \
		"$launcher" $form Title
	mapfile -d '' actual < "$record"
	if [[ "${actual[0]}" == '--app-name' && "${actual[1]}" == 'Ubuntu Test' ]]; then
		printf 'explicit app name %s was overridden\n' "$form" >&2
		exit 1
	fi
done

# Options after -- are positional, and the value of another option is not a flag.
run_launcher env \
	WSL_DISTRO_NAME='Ubuntu Test' \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$launcher" -- --app-name
assert_args 'summary after -- is not an app name' --app-name 'Ubuntu Test' -- --app-name

run_launcher env \
	WSL_DISTRO_NAME='Ubuntu Test' \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$launcher" -i -a Title
assert_args 'option value -a is not an app name' --app-name 'Ubuntu Test' -i -a Title

# Without WSL_DISTRO_NAME a non-empty name (os-release NAME or WSL) is added.
run_launcher env -u WSL_DISTRO_NAME \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$launcher" Title
mapfile -d '' actual < "$record"
if [[ "${actual[0]}" != '--app-name' || -z "${actual[1]}" || "${actual[2]}" != 'Title' ]]; then
	printf 'fallback app name: got %q\n' "${actual[@]}" >&2
	exit 1
fi


# Help and version are answered on the Linux side, without a backend.
version_output="$(env WSL_NOTIFY_SEND_EXE= PATH="$utility_bin" "$launcher" --version)"
[[ "$version_output" == "notify-send "* ]] || { printf 'version output = %q\n' "$version_output" >&2; exit 1; }

# The plugin options act on the Linux side and show no toast.
plugin_home="$temp_dir/plugin-home"
mkdir -p "$plugin_home"
plugin_file="$plugin_home/opencode/plugins/wsl-notify-send.js"
reset_record
env HOME="$plugin_home" XDG_CONFIG_HOME="$plugin_home" LAUNCHER_TEST_RECORD="$record" \
	WSL_NOTIFY_SEND_EXE="$backend" PATH="$fake_bin:$PATH" \
	"$launcher" --install-opencode-plugin > /dev/null
[[ -f "$plugin_file" ]] || { printf 'plugin was not installed\n' >&2; exit 1; }
[[ ! -s "$record" ]] || { printf 'plugin install reached the backend\n' >&2; exit 1; }

# A positional "install" is a summary, and so is the option after --.
run_launcher env WSL_NOTIFY_SEND_EXE="$backend" PATH="$fake_bin:$PATH" "$launcher" install
assert_args 'positional install' --app-name "$default_name" install
run_launcher env WSL_NOTIFY_SEND_EXE="$backend" PATH="$fake_bin:$PATH" "$launcher" -- --install-opencode-plugin
assert_args 'plugin option after --' --app-name "$default_name" -- --install-opencode-plugin

env HOME="$plugin_home" XDG_CONFIG_HOME="$plugin_home" "$launcher" --uninstall-opencode-plugin > /dev/null
[[ ! -e "$plugin_file" ]] || { printf 'plugin was not removed\n' >&2; exit 1; }

# Windows Terminal options pass through unchanged; the value of --match-title
# is not an icon option.
run_launcher env WSL_NOTIFY_SEND_EXE="$backend" PATH="$fake_bin:$PATH" \
	"$launcher" --skip-if-focused --match-title -i --focus-on-click Title
assert_args 'terminal options' --app-name "$default_name" --skip-if-focused --match-title -i --focus-on-click Title

# The environment variables that notify-send.exe reads are added to WSLENV,
# so WSL passes them to Windows.
env_backend="$temp_dir/env-backend.exe"
printf '%s\n' \
	'#!/usr/bin/env bash' \
	'printf "%s" "${WSLENV:-}" > "$LAUNCHER_TEST_RECORD"' > "$env_backend"
chmod +x "$env_backend"
reset_record
env -u WSL_NOTIFY_SEND_ICON -u WSL_NOTIFY_SEND_DEBUG -u WSL_NOTIFY_SEND_MATCH_TITLE -u WSL_NOTIFY_SEND_FOCUS_ON_CLICK \
	LAUNCHER_TEST_RECORD="$record" WSL_NOTIFY_SEND_EXE="$env_backend" PATH="$fake_bin:$PATH" \
	WSLENV='USERPROFILE/p' WSL_NOTIFY_SEND_SKIP_IF_FOCUSED=1 "$launcher" Title
[[ "$(<"$record")" == 'USERPROFILE/p:WSL_NOTIFY_SEND_SKIP_IF_FOCUSED' ]] || { printf 'WSLENV = %q\n' "$(<"$record")" >&2; exit 1; }

printf 'launcher integration tests passed\n'
