#!/usr/bin/env bash
set -euo pipefail
release_id=${1:?Usage: quartz-activate-release RELEASE_ID}
[[ "$release_id" =~ ^[a-zA-Z0-9_-]{1,100}$ ]] || { echo 'Invalid release ID' >&2; exit 1; }
site_root=/srv/quartz
release="$site_root/releases/$release_id"
[[ "$(realpath "$release")" == "$release" ]] || { echo 'Invalid release path' >&2; exit 1; }
[[ -f "$release/index.html" && -f "$release/static/contentIndex.json" ]] || { echo 'Incomplete release' >&2; exit 1; }
[[ -z "$(find "$release" -type l -print -quit)" ]] || { echo 'Symlinks are not allowed in a release' >&2; exit 1; }
[[ -z "$(find "$release" \( -name .git -o -name .obsidian -o -name .github -o -name '.env*' -o -name '*.pem' -o -name '*.key' \) -print -quit)" ]] || { echo 'Forbidden file in release' >&2; exit 1; }
python3 - "$release" <<'PY'
import json, pathlib, sys
release = pathlib.Path(sys.argv[1])
assert json.loads((release / 'static/contentIndex.json').read_text()), 'Empty content index'
PY
chmod -R u=rwX,go=rX "$release"
ln -s "$release" "$site_root/.current-$release_id"
mv -Tf "$site_root/.current-$release_id" "$site_root/current"
python3 - <<'PY'
import pathlib, re, shutil
base = pathlib.Path('/srv/quartz/releases').resolve()
current = pathlib.Path('/srv/quartz/current').resolve()
releases = sorted((p for p in base.iterdir() if p.is_dir() and not p.is_symlink() and re.fullmatch(r'[a-zA-Z0-9_-]{1,100}', p.name)), key=lambda p: p.stat().st_mtime, reverse=True)
keep = {current, *releases[:3]}
for release in releases:
    target = release.resolve()
    if target.parent != base:
        raise RuntimeError('Release outside expected directory')
    if target not in keep:
        shutil.rmtree(target)
PY
echo "Activated release: $release_id"
