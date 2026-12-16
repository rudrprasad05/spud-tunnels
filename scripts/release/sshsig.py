#!/usr/bin/env python3
"""Sign a file in OpenSSH's SSHSIG format with the Ed25519 release key.

Usage: sshsig.py <private-key.pem> <file>   (writes <file>.sshsig)

macOS ships a LibreSSL that cannot verify Ed25519 signatures, but its
ssh-keygen can, so the installer verifies this signature there.
"""
import base64
import hashlib
import os
import struct
import subprocess
import sys
import tempfile

NAMESPACE = b"spudshell"


def s(b):
    return struct.pack(">I", len(b)) + b


key, path = sys.argv[1], sys.argv[2]
with open(path, "rb") as f:
    digest = hashlib.sha512(f.read()).digest()
der = subprocess.run(["openssl", "pkey", "-in", key, "-pubout", "-outform", "DER"], check=True, capture_output=True).stdout
pub = s(b"ssh-ed25519") + s(der[-32:])
with tempfile.TemporaryDirectory() as d:
    tbs, out = os.path.join(d, "tbs"), os.path.join(d, "sig")
    with open(tbs, "wb") as f:
        f.write(b"SSHSIG" + s(NAMESPACE) + s(b"") + s(b"sha512") + s(digest))
    subprocess.run(["openssl", "pkeyutl", "-sign", "-rawin", "-inkey", key, "-in", tbs, "-out", out], check=True)
    with open(out, "rb") as f:
        raw = f.read()
blob = b"SSHSIG" + struct.pack(">I", 1) + s(pub) + s(NAMESPACE) + s(b"") + s(b"sha512") + s(s(b"ssh-ed25519") + s(raw))
b64 = base64.b64encode(blob).decode()
with open(path + ".sshsig", "w") as f:
    f.write("-----BEGIN SSH SIGNATURE-----\n")
    f.write("".join(b64[i:i + 70] + "\n" for i in range(0, len(b64), 70)))
    f.write("-----END SSH SIGNATURE-----\n")
