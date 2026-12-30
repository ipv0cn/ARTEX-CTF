#!/usr/bin/env python3
"""Carve Go embed.FS payload (name/data string-header structs) out of an ELF.

Usage: carve_embed.py <binary> <outdir> [prefix]
"""
import os, struct, sys

BIN, OUT = sys.argv[1], sys.argv[2]
PREFIX = sys.argv[3] if len(sys.argv) > 3 else "webui/dist/"

data = open(BIN, "rb").read()

# ELF section lookup
import subprocess, re
out = subprocess.run(["readelf", "-S", "-W", BIN], capture_output=True, text=True).stdout
secs = {}
for line in out.splitlines():
    m = re.match(r"\s*\[\s*\d+\]\s+(\S+)\s+\S+\s+([0-9a-f]+)\s+([0-9a-f]+)\s+([0-9a-f]+)", line)
    if m:
        secs[m.group(1)] = (int(m.group(2), 16), int(m.group(3), 16), int(m.group(4), 16))

ro_va, ro_off, ro_sz = secs[".rodata"]
ro = data[ro_off:ro_off + ro_sz]
ro_end = ro_va + ro_sz

def va2off(va):
    if not (ro_va <= va < ro_end):
        return None
    return ro_off + (va - ro_va)

# candidate sections to scan for struct arrays
scan = []
for name in (".noptrdata", ".data", ".rodata"):
    if name in secs:
        va, off, sz = secs[name]
        scan.append((name, off, sz))

found = {}
for name, off, sz in scan:
    o = off
    end = off + sz - 48
    while o < end:
        nptr, nlen, dptr, dlen = struct.unpack_from("<QQQQ", data, o)
        if 8 <= nlen <= 300 and 0 <= dlen <= 4_000_000:
            np = va2off(nptr)
            if np is not None and data[np:np+nlen].startswith(PREFIX.encode()):
                try:
                    nm = data[np:np+nlen].decode("utf-8")
                except UnicodeDecodeError:
                    o += 8; continue
                if all(32 <= ord(c) < 127 for c in nm) and "\x00" not in nm:
                    dp = va2off(dptr)
                    if dp is not None and dlen > 0 and dp + dlen <= len(data):
                        if nm not in found or found[nm][1] < dlen:
                            found[nm] = (dp, dlen, name, o)
        o += 8

print(f"found {len(found)} files", file=sys.stderr)
for nm, (dp, dlen, secname, o) in sorted(found.items()):
    rel = nm[len(PREFIX):] if nm.startswith(PREFIX) else nm
    dst = os.path.join(OUT, rel)
    os.makedirs(os.path.dirname(dst), exist_ok=True)
    with open(dst, "wb") as f:
        f.write(data[dp:dp+dlen])
    print(f"{nm}\t{dlen}")
