"""E4: replay every tracked .sqlite with two alan binaries; compare reports."""
import json, shutil, subprocess, sys, tempfile, pathlib
repo, old, new = sys.argv[1], sys.argv[2], sys.argv[3]
files = subprocess.run(["git", "ls-files", "*.sqlite"], cwd=repo, text=True, capture_output=True).stdout.split()
same = diff = both_err = 0
def rep(binary, src):
    with tempfile.TemporaryDirectory() as d:
        p = pathlib.Path(d) / "s.sqlite"; shutil.copy(pathlib.Path(repo) / src, p)
        r = subprocess.run([binary, "replay", "--db", str(p)], text=True, capture_output=True)
        out = r.stdout.strip()
        try:
            j = json.loads(out)
            if isinstance(j, dict) and j.get("Admission", "absent") is None: j.pop("Admission")
            return r.returncode, j
        except ValueError:
            return r.returncode, (out + r.stderr).strip()
for f in files:
    a, b = rep(old, f), rep(new, f)
    if a == b:
        same += 1
        if a[0] != 0: both_err += 1; print("both refuse:", f, str(a[1])[:120])
    else:
        diff += 1; print("DIFF:", f, a, b)
print(f"files={len(files)} identical={same} (both refuse={both_err}) different={diff}")
