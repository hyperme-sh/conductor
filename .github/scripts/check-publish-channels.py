"""Reject :test and :prod publication tags in the runtime publish job."""

from pathlib import Path
import re
import sys

WORKFLOW = Path(__file__).resolve().parents[1] / "workflows" / "test.yml"
FORBIDDEN = re.compile(r"\$repository:(?:test|prod)\b")
REQUIRED_LATEST = re.compile(r"\$repository:latest\b")
REQUIRED_SHA = re.compile(r"\$repository:sha-\$GITHUB_SHA\b")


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
    if not REQUIRED_SHA.search(publish):
        print(f"{path}: publish-runtime must push sha-$GITHUB_SHA")
        failed = True
    return int(failed)


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    path = Path(args[0]) if args else WORKFLOW
    return check_workflow(path)


if __name__ == "__main__":
    sys.exit(main())