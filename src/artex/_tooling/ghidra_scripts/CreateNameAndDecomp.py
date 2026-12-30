# CreateNameAndDecomp.py
# Phase A: create every main-module function with a name (for call resolution)
# Phase B: set bodies + plate comments, then decompile target functions.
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
allpath = args[2]
limit = int(args[3]) if len(args) > 3 else 0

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

def make(t):
    a = af.getAddress(hex(int(t["addr"])))
    b = af.getAddress(hex(int(t["end"]) - 1))
    f = fm.getFunctionAt(a)
    if f is None:
        try:
            f = createFunction(a, sanitize(t["name"]))
        except Exception:
            return None
    if f is None:
        return None
    try:
        f.setBody(AddressSet(a, b))
    except Exception:
        pass
    try:
        f.setName(sanitize(t["name"]), 0)
    except Exception:
        pass
    try:
        f.setCallingConvention("__fastcall")
    except Exception:
        pass
    try:
        listing.setComment(a, 1, t["name"])
    except Exception:
        pass
    return f

allf = json.load(open(allpath))
n = 0
for t in allf:
    if make(t):
        n += 1
print("named %d functions" % n)

ifc = DecompInterface()
ifc.openProgram(prog)
done = 0
for t in targets:
    if limit and done >= limit:
        break
    f = make(t)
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
print("done %d" % done)
