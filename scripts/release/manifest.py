#!/usr/bin/env python3
"""Write the release manifest for the artifacts in a directory.

Usage: manifest.py vX.Y.Z dist > dist/manifest.json

Each artifact is on its own line so the shell installer can read it without jq.
"""
import hashlib
import os
import re
import sys
from datetime import datetime, timedelta, timezone

version, d = sys.argv[1], sys.argv[2]
epoch = int(os.environ.get("SOURCE_DATE_EPOCH") or datetime.now(timezone.utc).timestamp())
published = datetime.fromtimestamp(epoch, timezone.utc)
# A signed manifest stays installable for a year (freeze-attack bound).
expires = published + timedelta(days=365)
channel = "prerelease" if "-" in version else "stable"
pat = re.compile(r"^spudshell-" + re.escape(version) + r"-([a-z0-9]+)-([a-z0-9]+)\.tar\.gz$")
arts = []
for name in sorted(os.listdir(d)):
    m = pat.match(name)
    if not m:
        continue
    data = open(os.path.join(d, name), "rb").read()
    arts.append((f"{m.group(1)}-{m.group(2)}", name, hashlib.sha256(data).hexdigest(), len(data)))
if not arts:
    sys.exit("no artifacts found")
fmt = "%Y-%m-%dT%H:%M:%SZ"
out = ["{",
       f'  "version": "{version}",',
       f'  "channel": "{channel}",',
       f'  "published": "{published.strftime(fmt)}",',
       f'  "expires": "{expires.strftime(fmt)}",',
       f'  "commit": "{os.environ.get("GITHUB_SHA", "")}",',
       '  "artifacts": {']
for i, (plat, name, sha, size) in enumerate(arts):
    comma = "," if i < len(arts) - 1 else ""
    out.append(f'    "{plat}": {{"file": "{name}", "sha256": "{sha}", "size": {size}}}{comma}')
out += ["  }", "}"]
print("\n".join(out))
