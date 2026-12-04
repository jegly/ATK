#!/usr/bin/env python3
"""Release only: pin snap/snapcraft.yaml to the .deb just published.

Usage: snap-pin-release.py <version> <deb-url> <deb-sha256>

snapcraft.yaml packages the published release .deb (by URL and checksum) so a
local `snapcraft pack` reproduces the released snap. After each release this
points it at the new .deb and sets the snap version. Fails loudly if the
expected lines aren't found.
"""
import pathlib
import re
import sys

if len(sys.argv) != 4:
    sys.exit(__doc__)
version, url, sha = sys.argv[1:]
if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
    sys.exit(f"bad version: {version}")
if not re.fullmatch(r"[0-9a-f]{64}", sha):
    sys.exit(f"bad sha256: {sha}")
if not re.fullmatch(r"https://\S+/atk_[0-9.]+_amd64\.deb", url):
    sys.exit(f"bad deb url: {url}")

path = pathlib.Path("snap/snapcraft.yaml")
text = path.read_text()
text, n_src = re.subn(
    r"(?m)^(\s+source: )\S*/atk_[0-9.]+_amd64\.deb\n(\s+source-type: deb\n)(\s+source-checksum: )\S+\n",
    lambda m: f"{m.group(1)}{url}\n{m.group(2)}{m.group(3)}sha256/{sha}\n",
    text,
)
text, n_ver = re.subn(r"(?m)^version: .*$", f"version: '{version}'", text, count=1)
if n_src != 1 or n_ver != 1:
    sys.exit(f"snapcraft.yaml didn't match (atk source: {n_src}, version: {n_ver}); update this script")
path.write_text(text)
print(f"snapcraft.yaml pinned to {url} ({version})")
