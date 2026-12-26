"""Packs the source code and a setup script into one file.

A name ending in .sh makes the Docker setup for Linux; anything else makes the Windows setup."""
import base64, hashlib, io, pathlib, sys, tarfile, zipfile

root = pathlib.Path(__file__).resolve().parent.parent
files = [p for p in sorted(root.rglob("*")) if p.is_file() and p.relative_to(root).parts[0] not in ("dist", "docs", ".git")
         and p.name != ".env" and p.suffix not in (".exe", ".cmd") and not p.name.startswith("testhook")]
buf = io.BytesIO()

if sys.argv[1].endswith(".sh"):
    with tarfile.open(fileobj=buf, mode="w:gz") as t:
        for p in files:
            info = t.gettarinfo(p, p.relative_to(root).as_posix())
            info.uid = info.gid = 0
            info.uname = info.gname = "root"
            with p.open("rb") as f:
                t.addfile(info, f)
    data = buf.getvalue()
    text = (root / "installer/setup-remote.sh").read_text(encoding="utf-8")
    text += "#WORLDBUILDER-SOURCE " + hashlib.sha256(data).hexdigest() + "\n" + base64.encodebytes(data).decode()
    out = pathlib.Path(sys.argv[1])
    out.write_bytes(text.encode("utf-8"))
    out.chmod(0o755)
    sys.exit()

with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for p in files:
        z.write(p, "worldbuilder/" + p.relative_to(root).as_posix())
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
