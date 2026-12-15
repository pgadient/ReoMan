#!/bin/sh
# Prints the text of a GitHub release: the section "## <version>" of
# CHANGELOG.md and which file to download for which computer.
#   sh scripts/release-notes.sh 0.1.31
set -e
v="$1"

# GitHub shows every line break of a release text: join the wrapped lines of
# a list item (indented continuation lines) into one.
unwrap() {
	awk '/^  +[^ -]/ && buf != "" { sub(/^ +/, ""); buf = buf " " $0; next }
		{ if (started) print buf; buf = $0; started = 1 }
		END { if (started) print buf }'
}
[ -n "$v" ] || { echo "usage: $0 <version>" >&2; exit 2; }

notes=$(awk -v v="$v" '
	/^## / { p = ($2 == v); next }
	p
' CHANGELOG.md | sed -e '/./,$!d' | unwrap)
if [ -z "$notes" ]; then
	echo "CHANGELOG.md has no section \"## $v\"" >&2
	exit 1
fi

printf '%s\n' "$notes"
cat <<EOF

## Download

| Computer | File |
|---|---|
| Windows PC | \`ReoMan-$v-win-x64.exe\` |
| Windows on ARM | \`ReoMan-$v-win-arm64.exe\` |
| Mac with M1 or newer | \`ReoMan-$v-macos-arm64.tar.gz\` |
| Mac with Intel | \`ReoMan-$v-macos-x64.tar.gz\` |
| Linux PC / NAS | \`ReoMan-$v-linux-x86_64\` |
| Raspberry Pi 4/5 (64-bit) | \`ReoMan-$v-linux-aarch64\` |
| Older Raspberry Pi (32-bit) | \`ReoMan-$v-linux-armv7\` |

Setup: see the [README](https://github.com/pgadient/ReoMan#readme). Mac: how to get past the first-start block is in the archive (README-macos.txt). Checksums: \`SHA256SUMS.txt\`.

Already installed? ReoMan shows the new version at the top; one click installs it (Mac: replace it by hand).
EOF
