#!/bin/sh
set -eu
cd "$(dirname "$0")"
go test ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -ldflags='-s -w' -o roborock-arm64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -buildvcs=false -trimpath -ldflags='-s -w' -o roborock-armv7 .
python3 - <<'PY'
import json
from pathlib import Path
from zipfile import ZipFile, ZIP_DEFLATED

for arch in ("arm64", "armv7"):
    m = json.loads(Path("plugin.json").read_text())
    m["arch"] = arch
    archive = Path(f"jarvis-plugin-{arch}.zip")
    with ZipFile(archive, "w", compression=ZIP_DEFLATED) as z:
        z.writestr("plugin.json", json.dumps(m, ensure_ascii=False, indent=2))
        for filename in ("icon.svg", "LICENSE", "THIRD_PARTY_NOTICES.txt"):
            z.write(filename, filename)
        z.write(f"roborock-{arch}", "roborock-control")
    with ZipFile(archive) as z:
        assert z.testzip() is None
PY
