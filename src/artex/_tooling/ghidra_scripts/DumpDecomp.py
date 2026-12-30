# DumpDecomp.py - create functions from pclntab JSON and decompile them.
# @category ARTEX
import json
import os
import re

from ghidra.program.model.address import AddressSet
from ghidra.app.decompiler import DecompInterface
from ghidra.util.task import ConsoleTaskMonitor
from java.io import FileWriter, BufferedWriter

args = getScriptArgs()
targets = json.load(open(args[0]))
outdir = args[1]
limit = int(args[2]) if len(args) > 2 else 0

prog = currentProgram
fm = prog.getFunctionManager()
af = prog.getAddressFactory()
listing = prog.getListing()
mon = ConsoleTaskMonitor()

def sanitize(name):
    n = name.replace("github.com/Autumn-27/artex/", "")
    n = re.sub(r"[^A-Za-z0-9_.$]", "_", n)
    if n.startswith("_"):
        n = "f" + n
    return n[:180]

count = 0
for t in targets:
    if limit and count >= limit:
        break
    a = af.getAddress(int(t["addr"]))
    b = af.getAddress(int(t["end"]) - 1)
    name = sanitize(t["name"])
    f = fm.getFunctionAt(a)
    if f is None:
        try:
            f = createFunction(a, name)
        except Exception as e:
            print("create failed %x %s: %s" % (int(t["addr"]), name, e))
            continue
    if f is None:
        print("null func %x" % int(t["addr"]))
        continue
    try:
        f.setBody(AddressSet(a, b))
    except Exception as e:
        print("body failed %x: %s" % (int(t["addr"]), e))
    try:
        f.setName(name, 0)
    except Exception:
        pass
    try:
        listing.setComment(a, 1, t["name"])
    except Exception:
        pass
    count += 1
print("created %d functions" % count)

ifc = DecompInterface()
ifc.openProgram(prog)
done = 0
for t in targets:
    if limit and done >= limit:
        break
    a = af.getAddress(int(t["addr"]))
    f = fm.getFunctionAt(a)
    if f is None:
        continue
    res = ifc.decompileFunction(f, 60, mon)
    if not res.decompileCompleted():
        continue
    code = res.getDecompiledFunction().getC()
    path = os.path.join(outdir, "%x_%s.c" % (int(t["addr"]), sanitize(t["name"])))
    w = BufferedWriter(FileWriter(path))
    w.write("// " + t["name"] + "\n")
    w.write(code)
    w.close()
    done += 1
    if done % 50 == 0:
        print("decompiled %d" % done)
print("decompiled total %d" % done)
