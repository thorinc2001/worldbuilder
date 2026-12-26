"""Packs the source code and setup.ps1 into one double-clickable file."""
import base64, hashlib, io, pathlib, sys, zipfile

root = pathlib.Path(__file__).resolve().parent.parent
buf = io.BytesIO()
with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for p in sorted(root.rglob("*")):
        rel = p.relative_to(root)
        if p.is_file() and rel.parts[0] not in ("dist", "docs", ".git") and p.suffix not in (".exe", ".cmd") and not p.name.startswith("testhook"):
            z.write(p, "worldbuilder/" + rel.as_posix())
data = buf.getvalue()
b64 = base64.b64encode(data).decode()
head = r'''@echo off
rem World Builder Setup: builds World Builder from the source code in this file and installs it.
rem The readable part is the script below. The long block at the end is the zipped source code.
setlocal DisableDelayedExpansion
title World Builder Setup
set "WS_SELF=%~f0"
"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -Command "$t=[IO.File]::ReadAllText($env:WS_SELF); $a=$t.IndexOf('#SETUP'+'-START'); $b=$t.LastIndexOf('#SETUP'+'-END'); & ([ScriptBlock]::Create($t.Substring($a,$b-$a)))"
set "RC=%ERRORLEVEL%"
echo.
pause
exit /b %RC%

#SETUP-START
'''
ps = (root / "installer/setup.ps1").read_text(encoding="ascii")
out = head + ps + "#SETUP-END\n\n::WORLDBUILDER-SOURCE " + hashlib.sha256(data).hexdigest() + "\n"
out += "\n".join(b64[i:i + 120] for i in range(0, len(b64), 120)) + "\n"
pathlib.Path(sys.argv[1]).write_bytes(out.replace("\n", "\r\n").encode("ascii"))
