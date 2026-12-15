#!/bin/sh
# Prints the text of a GitHub release: the section "## <version>" of
# CHANGELOG.md and which file to download for which computer.
#   sh scripts/release-notes.sh 0.1.30
set -e
v="$1"
[ -n "$v" ] || { echo "usage: $0 <version>" >&2; exit 2; }

notes=$(awk -v v="$v" '
	/^## / { p = ($2 == v); next }
	p
' CHANGELOG.md | sed -e '/./,$!d')
if [ -z "$notes" ]; then
	echo "CHANGELOG.md has no section \"## $v\"" >&2
	exit 1
fi

printf '%s\n' "$notes"
cat <<EOF

## Download

| Computer | Datei |
|---|---|
| Windows PC | \`ReoMan-$v-win-x64.exe\` |
| Windows auf ARM | \`ReoMan-$v-win-arm64.exe\` |
| Mac mit M1 und neuer | \`ReoMan-$v-macos-arm64.tar.gz\` |
| Mac mit Intel | \`ReoMan-$v-macos-x64.tar.gz\` |
| Linux PC / NAS | \`ReoMan-$v-linux-x86_64\` |
| Raspberry Pi 4/5 (64-bit) | \`ReoMan-$v-linux-aarch64\` |
| Älterer Raspberry Pi (32-bit) | \`ReoMan-$v-linux-armv7\` |

Einrichten: siehe [README](https://github.com/pgadient/ReoMan#readme). Mac: Anleitung zum ersten
Start liegt im Archiv (README-macos.txt). Prüfsummen: \`SHA256SUMS.txt\`.

Schon installiert? ReoMan zeigt die neue Version oben an und aktualisiert sich selbst
(Mac: von Hand ersetzen).
EOF
