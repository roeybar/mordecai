"""Pin checks for the Dockerfiles and the CI workflow."""
import re
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
DOCKERFILES = ["api/Dockerfile", "tools/Dockerfile"]


def read(name):
    return (ROOT / name).read_text(encoding="utf-8")


def froms(name):
    return re.findall(r"^FROM (\S+)", read(name), re.M)


@pytest.mark.parametrize("name", DOCKERFILES)
def test_base_images_carry_a_digest(name):
    assert froms(name) and all(re.fullmatch(r"\S+:\S+@sha256:[0-9a-f]{64}", f) for f in froms(name))


def test_the_python_images_match():
    assert froms("api/Dockerfile") == froms("tools/Dockerfile")


def test_actions_are_pinned_to_a_commit():
    uses = re.findall(r"uses: (\S+)", read(".github/workflows/ci.yml"))
    assert uses and all(re.fullmatch(r"[\w./-]+@[0-9a-f]{40}", u) for u in uses)
