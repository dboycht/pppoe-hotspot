#!/opt/homebrew/bin/bash
set -euo pipefail

if [[ $# -ne 3 ]]; then
  printf 'Usage: bash windows-lite/build.sh DOTNET CSC_DLL NET48_REFERENCE_DIR\n' >&2
  exit 2
fi

absolute() {
  if [[ "$1" = /* ]]; then printf '%s\n' "$1"; else printf '%s/%s\n' "$PWD" "$1"; fi
}

dotnet_path=$(absolute "$1")
roslyn_path=$(absolute "$2")
references=$(absolute "$3")
project=$(cd "$(dirname "$0")/.." && pwd)
cd "$project"

mkdir -p .tmp
work=$(mktemp -d "$PWD/.tmp/windows-lite-build.XXXXXXXX")
trap 'rm -r "$work"' EXIT
output="$PWD/out/pppoe-hotspot-windows-x64"
export DOTNET_CLI_HOME="$work"

GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags="-X main.defaultMode=desktop-worker" -o "$work/pppoe-hotspot-worker.exe" ./cmd/pppoe-diag
if command -v sha256sum >/dev/null 2>&1; then
  digest=$(sha256sum "$work/pppoe-hotspot-worker.exe")
elif command -v shasum >/dev/null 2>&1; then
  digest=$(shasum -a 256 "$work/pppoe-hotspot-worker.exe")
else
  printf 'Install sha256sum or shasum to verify the desktop worker.\n' >&2
  exit 1
fi
digest=${digest%%[[:space:]]*}
[[ "$digest" =~ ^[[:xdigit:]]{64}$ ]]
printf '%s\n' "$digest" > "$work/worker.sha256"

version=$(awk -F '"' '/^const Version = "/ { print $2 }' internal/diagnostic/model.go)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
printf '[assembly: System.Reflection.AssemblyInformationalVersion("%s")]\n[assembly: System.Reflection.AssemblyFileVersion("%s.0")]\n' \
  "$version" "$version" > "$work/AssemblyVersion.cs"

"$dotnet_path" "$roslyn_path" -nologo -noconfig -nostdlib -optimize+ -warnaserror+ \
  "-lib:$references" -r:mscorlib.dll -r:System.dll -r:System.Core.dll \
  -r:System.Drawing.dll -r:System.Windows.Forms.dll -r:System.Runtime.Serialization.dll \
  -r:System.Security.dll -r:System.Xml.dll -target:winexe -platform:x64 \
  -win32manifest:windows-lite/PppoeHotspot.manifest -win32icon:windows-lite/PppoeHotspot.ico \
  "-resource:$work/worker.sha256,Worker.Sha256" \
  "-out:$work/PppoeHotspot.exe" windows-lite/*.cs "$work/AssemblyVersion.cs"

mkdir -p "$output"
cp "$work/PppoeHotspot.exe" "$work/pppoe-hotspot-worker.exe" windows-lite/PppoeHotspot.exe.config "$output/"
file "$output/PppoeHotspot.exe" "$output/pppoe-hotspot-worker.exe"
