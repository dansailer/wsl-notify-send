#!/usr/bin/env bash
set -euo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
wrapper="$root_dir/bin/notify-send"
bash_path="$(command -v bash)"
temp_dir="$(mktemp -d)"
trap 'rm -rf "$temp_dir"' EXIT

backend="$temp_dir/notify-send.exe"
record="$temp_dir/args"
fake_bin="$temp_dir/fake-bin"
utility_bin="$temp_dir/utility-bin"
mkdir -p "$fake_bin" "$utility_bin"
ln -s "$(command -v readlink)" "$utility_bin/readlink"
ln -s "$(command -v dirname)" "$utility_bin/dirname"

printf '%s\n' \
  '#!/usr/bin/env bash' \
  'set -euo pipefail' \
  ': "${WRAPPER_TEST_RECORD:?}"' \
  'printf "%s\\0" "$@" > "$WRAPPER_TEST_RECORD"' \
  'exit "${WRAPPER_TEST_EXIT:-0}"' > "$backend"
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

run_wrapper() {
	reset_record
	WRAPPER_TEST_RECORD="$record" "$@"
}

# Expected default app name on this machine, computed like the wrapper does.
if [[ -n "${WSL_DISTRO_NAME:-}" ]]; then
	default_name="$WSL_DISTRO_NAME"
else
	default_name="$(sed -n 's/^NAME=//p' /etc/os-release 2>/dev/null | head -n 1 | tr -d '')"
	default_name="${default_name#\"}"
	default_name="${default_name%\"}"
	[[ -n "$default_name" ]] || default_name="WSL"
fi

icon="$temp_dir/icon.png"
printf 'icon' > "$icon"
converted_icon='C:\converted\icon.png'

run_wrapper env \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" \
	--app-name 'app name' --icon "$icon" -- '-summary' 'body with spaces'
assert_args 'explicit backend' \
	--app-name 'app name' --icon "$converted_icon" -- '-summary' 'body with spaces'

run_wrapper env \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" \
	--icon warning Title
assert_args 'stock icon' --app-name "$default_name" --icon warning Title

run_wrapper env \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" \
	-i "$icon" --app-icon="$icon" -n "$icon" -i"$icon" -n"$icon" Title
assert_args 'icon forms' \
	--app-name "$default_name" -i "$converted_icon" --app-icon="$converted_icon" -n "$converted_icon" \
	-i"$converted_icon" -n"$converted_icon" Title

companion_dir="$temp_dir/companion"
mkdir -p "$companion_dir"
cp "$wrapper" "$companion_dir/notify-send"
cp "$backend" "$companion_dir/notify-send.exe"
run_wrapper env PATH="$fake_bin:$PATH" "$bash_path" "$companion_dir/notify-send" Title
assert_args "companion backend" --app-name "$default_name" Title

run_wrapper env \
	WSL_NOTIFY_SEND_EXE= \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" Title
assert_args "PATH fallback" --app-name "$default_name" Title

if WRAPPER_TEST_RECORD="$record" WRAPPER_TEST_EXIT=17 \
	env WSL_NOTIFY_SEND_EXE="$backend" PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" Title; then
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
if env WSL_NOTIFY_SEND_EXE= PATH="$utility_bin" "$bash_path" "$wrapper" Title 2>"$missing_stderr"; then
	printf 'missing backend unexpectedly succeeded\n' >&2
	exit 1
else
	status=$?
	if [[ "$status" -ne 127 ]] || ! grep -q 'Windows backend not found' "$missing_stderr"; then
		printf 'missing backend status = %d, stderr = %s\n' "$status" "$(<"$missing_stderr")" >&2
		exit 1
	fi
fi

# Default app name: WSL_DISTRO_NAME wins.
run_wrapper env \
	WSL_DISTRO_NAME='Ubuntu Test' \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" Title
assert_args 'default app name from WSL_DISTRO_NAME' --app-name 'Ubuntu Test' Title

# An explicit app name is kept, in every spelling.
for form in '--app-name custom' '-a custom' '--app-name=custom' '-acustom'; do
	# shellcheck disable=SC2086
	run_wrapper env \
		WSL_DISTRO_NAME='Ubuntu Test' \
		WSL_NOTIFY_SEND_EXE="$backend" \
		PATH="$fake_bin:$PATH" \
		"$bash_path" "$wrapper" $form Title
	mapfile -d '' actual < "$record"
	if [[ "${actual[0]}" == '--app-name' && "${actual[1]}" == 'Ubuntu Test' ]]; then
		printf 'explicit app name %s was overridden\n' "$form" >&2
		exit 1
	fi
done

# Options after -- are positional, and the value of another option is not a flag.
run_wrapper env \
	WSL_DISTRO_NAME='Ubuntu Test' \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" -- --app-name
assert_args 'summary after -- is not an app name' --app-name 'Ubuntu Test' -- --app-name

run_wrapper env \
	WSL_DISTRO_NAME='Ubuntu Test' \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" -i -a Title
assert_args 'option value -a is not an app name' --app-name 'Ubuntu Test' -i -a Title

# Without WSL_DISTRO_NAME a non-empty name (os-release NAME or WSL) is added.
run_wrapper env -u WSL_DISTRO_NAME \
	WSL_NOTIFY_SEND_EXE="$backend" \
	PATH="$fake_bin:$PATH" \
	"$bash_path" "$wrapper" Title
mapfile -d '' actual < "$record"
if [[ "${actual[0]}" != '--app-name' || -z "${actual[1]}" || "${actual[2]}" != 'Title' ]]; then
	printf 'fallback app name: got %q\n' "${actual[@]}" >&2
	exit 1
fi

printf 'wrapper integration tests passed\n'
