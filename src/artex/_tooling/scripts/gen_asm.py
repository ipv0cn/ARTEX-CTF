#!/usr/bin/env python3
import json, os, re, subprocess, sys
B = "/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-linux-x64/artex"
OUT = "/home/xiaoliu/桌面/ARTEX/_re/asm"
targets = json.load(open("/home/xiaoliu/桌面/ARTEX/_re/decomp-targets.json"))

def san(n):
    n = n.replace("github.com/Autumn-27/artex/", "")
    return re.sub(r"[^A-Za-z0-9_.$-]", "_", n)[:180]

for t in targets:
    pkg = t["name"].split("/artex/", 1)[1].split(".", 1)[0] if "/artex/" in t["name"] else "main"
    d = os.path.join(OUT, pkg)
    os.makedirs(d, exist_ok=True)
    p = os.path.join(d, "%x_%s.S" % (t["addr"], san(t["name"])))
    av = hex(t["addr"]); bv = hex(t["end"])
    r = subprocess.run(["objdump", "-d", "--no-show-raw-insn",
                        "--start-address=" + av, "--stop-address=" + bv, B],
                       capture_output=True, text=True)
    lines = [l for l in r.stdout.splitlines() if not l.startswith("Disassembly") and not l.strip().endswith(":")]
    with open(p, "w") as f:
        f.write("# " + t["name"] + "\n")
        f.write("\n".join(lines) + "\n")
print("wrote", len(targets))
