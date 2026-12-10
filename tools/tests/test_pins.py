"""Pin checks for the Dockerfiles, the npm lockfile, nginx and the CI workflow."""
import json
import re
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
DOCKERFILES = ["api/Dockerfile", "tools/Dockerfile", "web/Dockerfile", "e2e/Dockerfile"]


def read(name):
    return (ROOT / name).read_text(encoding="utf-8")


def froms(name):
    return re.findall(r"^FROM (\S+)", read(name), re.M)


@pytest.mark.parametrize("name", DOCKERFILES)
def test_base_images_carry_a_digest(name):
    assert froms(name) and all(re.fullmatch(r"\S+:\S+@sha256:[0-9a-f]{64}", f) for f in froms(name))


def test_the_python_images_match():
    assert froms("api/Dockerfile") == froms("tools/Dockerfile")


def test_playwright_image_package_and_lockfile_match():
    want = json.loads(read("e2e/package.json"))["devDependencies"]["@playwright/test"]
    assert re.search(r"playwright:v([0-9.]+)-", froms("e2e/Dockerfile")[0]).group(1) == want
    packages = json.loads(read("e2e/package-lock.json"))["packages"]
    for name in ("@playwright/test", "playwright", "playwright-core"):
        assert packages[f"node_modules/{name}"]["version"] == want
    assert "RUN npm ci " in read("e2e/Dockerfile") and "npm install" not in read("e2e/Dockerfile")


def test_actions_are_pinned_to_a_commit():
    uses = re.findall(r"uses: (\S+)", read(".github/workflows/ci.yml"))
    assert uses and all(re.fullmatch(r"[\w./-]+@[0-9a-f]{40}", u) for u in uses)


def test_nginx_states_its_upstream_connection():
    conf = read("web/nginx.conf")
    assert conf.count("proxy_pass ") == conf.count("proxy_set_header Connection close;") == 2
    assert "proxy_http_version 1.0;" in conf
