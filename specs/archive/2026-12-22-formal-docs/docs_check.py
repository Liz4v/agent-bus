import re, subprocess, sys, pathlib
BASE = "1f361bb"
root = pathlib.Path(sys.argv[1])
old = subprocess.run(["git", "-C", str(root), "show", BASE + ":README.md"], capture_output=True, text=True, check=True).stdout
files = [p for p in [root / "README.md", root / "CONTRIBUTING.md", *sorted((root / "docs").rglob("*.md"))] if p.exists()]
norm = lambda s: re.sub(r"\s+", " ", s.replace("\\|", "|")).strip()
new = norm("\n".join(p.read_text() for p in files))
spans, fence = set(), False
for line in old.splitlines():
    if line.startswith("```"):
        fence = not fence
    elif fence:
        if line.strip():
            spans.add(norm(re.sub(r"\s+#.*$", "", line)))
    else:
        spans |= {norm(s) for s in re.findall(r"`([^`]+)`", line)}
print("== literals of the old README missing from the new docs")
for s in sorted(spans):
    if s and s not in new:
        print("  ", s)
print("== paragraphs and list items over 110 words")
for p in files:
    fence = False
    for n, line in enumerate(p.read_text().splitlines(), 1):
        if line.startswith("```"):
            fence = not fence
        if not fence and not line.startswith(("|", ">")) and len(line.split()) > 110:
            print(f"   {p.relative_to(root)}:{n}: {len(line.split())} words")
