#!/usr/bin/env python3
"""CI only: make snap/snapcraft.yaml package the .deb this workflow just built.

snapcraft.yaml normally pulls the published release .deb by URL and checksum,
so a local `snapcraft pack` reproduces the released snap. In CI we want the
snap of *this* commit instead, so the atk part's source is pointed at
build/atk_<version>_amd64.deb (built earlier in the same workflow run, so the
pinned checksum no longer applies) and the snap version is set to match.

Edits the file in place; fails loudly if the expected lines aren't found, so a
change to snapcraft.yaml can't silently ship the old release.
"""
import glob
import pathlib
import re
import sys

debs = glob.glob("build/atk_*_amd64.deb")
if len(debs) != 1:
    sys.exit(f"expected exactly one .deb in build/, found: {debs}")
deb = debs[0]
m = re.search(r"atk_([0-9]+\.[0-9]+\.[0-9]+)_amd64\.deb$", deb)
if not m:
    sys.exit(f"can't read the version from {deb}")
version = m.group(1)

path = pathlib.Path("snap/snapcraft.yaml")
text = path.read_text()

# The atk part: "source: <url>/atk_X_amd64.deb", "source-type: deb", "source-checksum: ...".
text, n_src = re.subn(
    r"(?m)^(\s+source: )\S*/atk_[0-9.]+_amd64\.deb\n(\s+source-type: deb\n)\s+source-checksum: \S+\n",
    lambda mm: f"{mm.group(1)}{deb}\n{mm.group(2)}",
    text,
)
text, n_ver = re.subn(r"(?m)^version: .*$", f"version: '{version}'", text, count=1)

if n_src != 1 or n_ver != 1:
    sys.exit(f"snapcraft.yaml didn't match (atk source: {n_src}, version: {n_ver}); update this script")

path.write_text(text)
print(f"snapcraft.yaml now packages {deb} as version {version}")
