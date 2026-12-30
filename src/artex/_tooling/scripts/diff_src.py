#!/usr/bin/env python3
import os, re, sys, json

PROJ = "/home/xiaoliu/桌面/ARTEX/_re/0.4.8-source-projection.txt"
SRC = "/home/xiaoliu/桌面/ARTEX/_re/artex-0.3.15-src/github.com/Autumn-27/artex@v0.3.15"
MOD = "github.com/Autumn-27/artex/"

# parse projection
pkgs = {}
cur = None
for line in open(PROJ, encoding="utf-8", errors="replace"):
    line = line.rstrip("\n")
    if line.startswith("Package "):
        name = line.split("Package ", 1)[1].split(":", 1)[0].strip()
        if name.startswith(MOD):
            cur = name[len(MOD):]
            pkgs.setdefault(cur, {})
        elif name == "main":
            cur = "cmd/artex"
            pkgs.setdefault(cur, {})
        else:
            cur = None
        continue
    if cur is None:
        # package lines like db.(*DB).database/sql have empty file path
        continue
    m = re.match(r"\t?File: (\S+)", line)
    if m:
        f = m.group(1)
        if f.startswith("<"):
            continue
        pkgs[cur].setdefault(f, [])
        continue
    m = re.match(r"\t(.+?)(?: Lines:.*)?$", line)
    if m and not line.startswith("Package"):
        fn = m.group(1).strip()
        if fn.startswith("File:") or fn.startswith("Package"):
            continue
        # add to last file
        last = None
        for f in pkgs[cur]:
            last = f
        if last:
            pkgs[cur][last].append(fn)

# source file map
def src_files(pkg):
    d = os.path.join(SRC, pkg)
    if not os.path.isdir(d):
        return set()
    return {f for f in os.listdir(d) if f.endswith(".go")}

def src_funcs(pkg, file):
    p = os.path.join(SRC, pkg, file)
    if not os.path.isfile(p):
        return set()
    txt = open(p, encoding="utf-8", errors="replace").read()
    out = set()
    for m in re.finditer(r"^func\s+(?:\(([^)]*)\)\s*)?([A-Za-z_]\w*)", txt, re.M):
        recv, name = m.group(1), m.group(2)
        if recv:
            rt = recv.split()[-1].lstrip("*")
            out.add(f"(*{rt}).{name}")
        else:
            out.add(name)
    return out

rep = {"new_packages": [], "new_files": [], "new_funcs": {}, "removed_files": [], "shared_func_counts": {}}
for pkg, files in sorted(pkgs.items()):
    sf = src_files(pkg)
    if not sf and not os.path.isdir(os.path.join(SRC, pkg)):
        rep["new_packages"].append(pkg)
    for f, funcs in sorted(files.items()):
        if f not in sf:
            rep["new_files"].append(f"{pkg}/{f}")
            rep["new_funcs"][f"{pkg}/{f}"] = funcs
        else:
            old = src_funcs(pkg, f)
            new = [x for x in funcs if x not in old]
            gone = [x for x in old if x not in set(funcs) and not x.startswith("init")]
            if new or gone:
                rep["shared_func_counts"][f"{pkg}/{f}"] = {"new": new, "gone": gone}
    for f in sf - set(files):
        rep["removed_files"].append(f"{pkg}/{f}")

print(json.dumps(rep, ensure_ascii=False, indent=1))
print("SUMMARY", file=sys.stderr)
print("new packages:", len(rep["new_packages"]), "new files:", len(rep["new_files"]),
      "new funcs:", sum(len(v) for v in rep["new_funcs"].values()),
      "changed shared files:", len(rep["shared_func_counts"]), "removed files:", len(rep["removed_files"]), file=sys.stderr)
