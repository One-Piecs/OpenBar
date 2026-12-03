#!/usr/bin/env bash
set -euo pipefail

REPO="One-Piecs/OpenBar"

BASE_REF="main"
TIMESTAMP="$(date '+%Y%m%d%H%M')"
VERSION_OVERRIDE=""
DRY_RUN=false
WATCH=false
ALLOW_DIRTY=false

usage() {
  cat <<'EOF'
Usage: tools/release.sh [options]

Trigger a GitHub Actions release build (.github/workflows/release.yml) without
building binaries locally. Computes <upstream-version>.<YYYYMMDDHHMM>, updates
work/mygo.json and CHANGELOG.fork.md, commits, tags v<version>, and pushes.

Options:
  --base-ref <ref>           Upstream git ref used to read base version (default: main)
  --timestamp <YYYYMMDDHHMM> Timestamp suffix for version (default: current local YYYYMMDDHHMM)
  --version <version>        Explicit version override (default: <base>.<timestamp>)
  --dry-run                  Validate version and notes without modifying files or pushing
  --watch                    Wait for the triggered GitHub Actions run to complete
  --allow-dirty              Allow uncommitted changes on tracked files
  -h, --help                 Show this help message
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --base-ref)
      BASE_REF="${2:?missing value for --base-ref}"
      shift 2
      ;;
    --timestamp)
      TIMESTAMP="${2:?missing value for --timestamp}"
      shift 2
      ;;
    --version)
      VERSION_OVERRIDE="${2:?missing value for --version}"
      shift 2
      ;;
    --dry-run)
      DRY_RUN=true
      shift
      ;;
    --watch)
      WATCH=true
      shift
      ;;
    --allow-dirty)
      ALLOW_DIRTY=true
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

ROOT_DIR="$(git rev-parse --show-toplevel)"
cd "$ROOT_DIR"

BRANCH="$(git branch --show-current)"
if [ "$DRY_RUN" = false ] && [ -z "$BRANCH" ]; then
  echo "Error: detached HEAD is not supported when tagging/pushing a release." >&2
  exit 1
fi

BASE_VERSION="$(
  git show "${BASE_REF}:work/mygo.json" | python3 -c '
import json, sys
data = json.load(sys.stdin)
v = str(data.get("version", "")).strip()
if not v:
    raise SystemExit("empty version in base ref work/mygo.json")
print(v)
'
)"
VERSION="${VERSION_OVERRIDE:-${BASE_VERSION}.${TIMESTAMP}}"
TAG="v${VERSION}"

echo "==> Target repository : ${REPO}"
echo "==> Branch            : ${BRANCH:-<detached>}"
echo "==> Base ref / version: ${BASE_REF} (${BASE_VERSION})"
echo "==> Release version   : ${VERSION} (tag: ${TAG})"

if [ "$ALLOW_DIRTY" = false ]; then
  if ! git diff --quiet || ! git diff --cached --quiet; then
    echo "Error: tracked working tree has uncommitted changes. Commit or stash first, or pass --allow-dirty." >&2
    exit 1
  fi
fi

if git rev-parse -q --verify "refs/tags/${TAG}" >/dev/null; then
  echo "Error: local tag ${TAG} already exists." >&2
  exit 1
fi

if [ "$DRY_RUN" = false ]; then
  if [ -n "$(git ls-remote --tags origin "refs/tags/${TAG}")" ]; then
    echo "Error: remote tag ${TAG} already exists on origin." >&2
    exit 1
  fi
  if [ "$WATCH" = true ] && { ! command -v gh >/dev/null 2>&1 || ! gh auth status >/dev/null 2>&1; }; then
    echo "Error: --watch requires authenticated GitHub CLI (gh)." >&2
    exit 1
  fi
fi

# Validate CHANGELOG.fork.md has either "## <version>" or a non-empty "## 未发布" section.
python3 - "$ROOT_DIR/CHANGELOG.fork.md" "$VERSION" <<'PY'
import pathlib, sys

changelog_path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
lines = changelog_path.read_text(encoding="utf-8").replace("\r\n", "\n").split("\n")

def heading_token(rest: str) -> str:
    fields = rest.split()
    if not fields:
        return ""
    tok = fields[0]
    if tok.startswith("[") and "]" in tok:
        tok = tok[1:tok.index("]")]
    return tok.removeprefix("v")

target_idx = None
unreleased_idx = None
for i, line in enumerate(lines):
    if not line.startswith("## "):
        continue
    rest = line[3:].strip()
    if heading_token(rest) == version:
        target_idx = i
        break
    if unreleased_idx is None and rest.startswith("未发布"):
        unreleased_idx = i

idx = target_idx if target_idx is not None else unreleased_idx
if idx is None:
    raise SystemExit(f"CHANGELOG.fork.md has neither '## {version}' nor '## 未发布' section.")

notes_lines = []
for line in lines[idx + 1:]:
    if line.startswith("## "):
        break
    notes_lines.append(line)

if not "\n".join(notes_lines).strip():
    raise SystemExit(f"Release notes in CHANGELOG.fork.md under '{lines[idx]}' are empty.")
PY

if [ "$DRY_RUN" = true ]; then
  echo "==> Dry run OK: ready to update work/mygo.json + CHANGELOG.fork.md, tag ${TAG}, and push to trigger GitHub Actions."
  exit 0
fi

python3 - "$ROOT_DIR/work/mygo.json" "$VERSION" <<'PY'
import json, pathlib, sys
path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
data = json.loads(path.read_text(encoding="utf-8"))
data["version"] = version
path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
PY

python3 - "$ROOT_DIR/CHANGELOG.fork.md" "$VERSION" "$BASE_VERSION" <<'PY'
import pathlib, sys

changelog_path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
base_version = sys.argv[3]
lines = changelog_path.read_text(encoding="utf-8").replace("\r\n", "\n").split("\n")

def heading_token(rest: str) -> str:
    fields = rest.split()
    if not fields:
        return ""
    tok = fields[0]
    if tok.startswith("[") and "]" in tok:
        tok = tok[1:tok.index("]")]
    return tok.removeprefix("v")

for i, line in enumerate(lines):
    if not line.startswith("## "):
        continue
    rest = line[3:].strip()
    if heading_token(rest) == version:
        break
    if rest.startswith("未发布"):
        lines[i] = f"## {version} (基于上游 v{base_version})"
        changelog_path.write_text("\n".join(lines), encoding="utf-8")
        break
PY

echo "==> Committing ${TAG} metadata and pushing branch + tag..."
git add work/mygo.json CHANGELOG.fork.md
git commit -m "Release ${TAG}"
git tag -a "${TAG}" -m "OpenBar ${TAG}"
git push origin "${BRANCH}" "${TAG}"

HEAD_SHA="$(git rev-parse HEAD)"
echo "==> Pushed tag ${TAG}. GitHub Actions will test, build, sign, and publish the release:"
echo "    https://github.com/${REPO}/actions"

if [ "$WATCH" = true ]; then
  echo "==> Waiting for GitHub Actions run for ${TAG}..."
  RUN_ID=""
  for _ in $(seq 1 20); do
    RUN_ID="$(
      gh run list --repo "${REPO}" --commit "${HEAD_SHA}" --limit 10 --json databaseId,headSha,headBranch,workflowName | python3 -c '
import json, sys
sha, tag = sys.argv[1], sys.argv[2]
for item in json.load(sys.stdin):
    if item.get("headSha") == sha and item.get("headBranch") == tag and item.get("workflowName") == "Release":
        print(item["databaseId"])
        break
' "$HEAD_SHA" "$TAG"
    )"
    if [ -n "$RUN_ID" ]; then
      break
    fi
    sleep 3
  done
  if [ -z "$RUN_ID" ]; then
    echo "Error: timed out waiting for GitHub Actions run for tag ${TAG}." >&2
    exit 1
  fi
  gh run watch "$RUN_ID" --repo "${REPO}" --exit-status
  gh release view "$TAG" --repo "${REPO}" --json url --jq .url
fi
