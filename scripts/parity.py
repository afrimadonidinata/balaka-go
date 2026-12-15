"""Reconcile source inventory and executable destinations. No network required."""
import argparse
import collections
import csv
import hashlib
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]
BASE = ROOT / "docs/java-baseline.csv"
TEST = re.compile(r"@(?:Test|ParameterizedTest|RepeatedTest|TestFactory|TestTemplate)\b")


def source_index(java):
    root = java / "src/test/java/com/artivisi/accountingfinance"
    for path in sorted(root.rglob("*.java")):
        text = path.read_text()
        count = len(TEST.findall(text))
        if count or path.name.endswith("Test.java"):
            yield (path.relative_to(root).as_posix(), hashlib.sha256(path.read_bytes()).hexdigest(),
                   str(count), ",".join(re.findall(r'@Tag\("([^"]+)"\)', text)))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--java", type=pathlib.Path)
    parser.add_argument("--require-complete", action="store_true")
    args = parser.parse_args()
    with BASE.open() as f:
        rows = list(csv.DictReader(f))
    baseline = {r["source"]: r for r in rows}
    if len(baseline) != len(rows) or len(rows) != 295:
        sys.exit("Missing or duplicate entries in pinned Java inventory")
    if args.java:
        actual = list(source_index(args.java))
        if actual != [(r["source"], r["sha256"], r["annotations"], r["tags"]) for r in rows]:
            sys.exit("Java source inventory or content differs from f06fd530")
    seen = set()
    totals = collections.Counter()
    for line in (ROOT / "PARITY.md").read_text().splitlines():
        if not line.startswith("- ["):
            continue
        match = re.fullmatch(r"- \[([ x])\] (\S+\.java)(?: → (.+))?", line)
        if not match:
            sys.exit("Malformed inventory entry " + line)
        check, source, proof = match.groups()
        if source in seen or source not in baseline:
            sys.exit("Duplicate or unknown source " + source)
        seen.add(source)
        if check == "x" and (not proof or "partial" in proof.lower()):
            sys.exit("Missing complete mapping for " + source)
        if proof:
            for target in proof.split(" (")[0].split(" + "):
                if not re.fullmatch(r"(?:browser/[\w-]+\.mjs|[\w/-]+_test\.go)", target) or not (ROOT / target).is_file():
                    sys.exit("Missing test file " + target + " for " + source)
        status = "mapped" if check == "x" else "partial" if proof else "unmapped"
        totals[status] += 1
        print(f"{status:10} #{baseline[source]['issue']} {source}")
    if seen != set(baseline):
        sys.exit("Missing rows " + str(set(baseline) - seen))
    print(dict(totals))
    if args.require_complete and totals["mapped"] != len(rows):
        sys.exit("Full Java parity is pending")


if __name__ == "__main__":
    main()
