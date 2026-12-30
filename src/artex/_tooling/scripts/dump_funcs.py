#!/usr/bin/env python3
"""Dump function table (name, entry, end, file, line) from a Go 1.27 ELF."""
import struct, json, sys, subprocess, re

B = sys.argv[1]
OUT = sys.argv[2]

data = open(B, "rb").read()
# locate .gopclntab section via readelf
r = subprocess.run(["readelf", "-S", "-W", B], capture_output=True, text=True).stdout
sec = {}
for line in r.splitlines():
    m = re.match(r"\s*\[\s*\d+\]\s+(\S+)\s+\S+\s+([0-9a-f]+)\s+([0-9a-f]+)\s+([0-9a-f]+)", line)
    if m:
        sec[m.group(1)] = tuple(int(x, 16) for x in m.groups()[1:])
va, off, sz = sec[".gopclntab"]
text_va, text_off, text_sz = sec[".text"]

base = off
nfunc = struct.unpack_from("<Q", data, base + 8)[0]
pcln = struct.unpack_from("<Q", data, base + 0x40)[0]
fntab = struct.unpack_from("<Q", data, base + 0x20)[0]

entries = []
for i in range(nfunc):
    e, fo = struct.unpack_from("<II", data, base + pcln + i * 8)
    no = struct.unpack_from("<i", data, base + pcln + fo + 4)[0]
    raw = data[base + fntab + no: base + fntab + no + 400].split(b"\0")[0]
    name = raw.decode("utf-8", "replace")
    entries.append((text_va + e, name))

entries.sort()
funcs = []
for i, (addr, name) in enumerate(entries):
    end = entries[i + 1][0] if i + 1 < len(entries) else text_va + text_sz
    funcs.append({"addr": addr, "end": end, "name": name})

json.dump(funcs, open(OUT, "w"), ensure_ascii=False, indent=0)
print(f"{len(funcs)} functions -> {OUT}")
