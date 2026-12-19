"""Reject :test and :prod publication tags in the runtime publish job."""

from pathlib import Path
import re
import sys

WORKFLOW = Path(__file__).resolve().parents[1] / "workflows" / "test.yml"
FORBIDDEN = re.compile(r"\$repository:(?:test|prod)\b")
REQUIRED_LATEST = re.compile(r"\$repository:latest\b")
REQUIRED_SHA_TAG = re.compile(r'sha_tag="\$repository:sha-\$GITHUB_SHA"')
REQUIRED_SHA_PULL = re.compile(r'docker pull "\$sha_tag" >/dev/null 2>"\$pull_err"')
REQUIRED_SHA_INSPECT = re.compile(
    r'existing_id=\$\(docker image inspect "\$sha_tag" --format \'\{\{\.Id\}\}\'\)'
)
FORBIDDEN_COMBINED_PULL = re.compile(
    r"existing_id=\$\([^)]*docker pull \"\$sha_tag\"",
    re.DOTALL,
)
REQUIRED_SHA_IMMUTABLE = re.compile(
    r"different bytes|skipping sha push|refusing to publish",
    re.DOTALL,
)


def check_workflow(path: Path) -> int:
    text = path.read_text(encoding="utf-8")
    marker = "publish-runtime:"
    if marker not in text:
        print(f"{path}: missing {marker} job")
        return 1
    publish = text.split(marker, 1)[1]
    failed = False
    if FORBIDDEN.search(publish):
        print(f"{path}: publish-runtime must not push :test or :prod channel aliases")
        failed = True
    if not REQUIRED_LATEST.search(publish):
        print(f"{path}: publish-runtime must push :latest")
        failed = True
    if not REQUIRED_SHA_TAG.search(publish):
        print(f"{path}: publish-runtime must define sha-$GITHUB_SHA tag")
        failed = True
    if FORBIDDEN_COMBINED_PULL.search(publish):
        print(f"{path}: publish-runtime must not combine docker pull stdout with image inspect")
        failed = True
    if not REQUIRED_SHA_PULL.search(publish):
        print(f"{path}: publish-runtime must docker pull sha tag with stderr captured separately")
        failed = True
    if not REQUIRED_SHA_INSPECT.search(publish):
        print(f"{path}: publish-runtime must read image id from docker image inspect only")
        failed = True
    if not REQUIRED_SHA_IMMUTABLE.search(publish):
        print(f"{path}: publish-runtime must guard immutable sha-$GITHUB_SHA on rerun")
        failed = True
    return int(failed)


def main() -> int:
    return check_workflow(WORKFLOW)


if __name__ == "__main__":
    sys.exit(main())