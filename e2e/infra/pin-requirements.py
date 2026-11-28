"""Pin the VCS dependencies in the TestY 2.2.1 production requirements."""

from pathlib import Path
import re
import sys

COMMITS = {
    "allure-uploader-v2": "74489db2a3aae5cc5027d7e4ca4d1cc35bee82d9",
    "defect-report": "178c539e6929385785272447f4fa49643bb3b022",
    "django-mptt": "d371790fa1e311f784ff20790ac771c924dcfc5a",
    "plugin-example": "1895a91304ae756fdf0e04b0d3b11a057e6f94c8",
    "test-plan-exporter": "ef849a915406503107e8d49a80d97e38500fd483",
    "testrail_migrator": "8fac752419938188c93d493f03e35d161ff5d888",
}

path = Path(sys.argv[1])
pattern = re.compile(r"^(.*git\+https://gitlab-pub\.yadro\.com/testy/([^/]+)\.git)(?:@[^\s]+)?$")
requirements = []
seen = set()
for line in path.read_text().splitlines():
    if "git+" in line:
        match = pattern.fullmatch(line)
        if match is None or match[2] not in COMMITS or match[2] in seen:
            raise SystemExit("Unexpected VCS dependency in upstream requirements")
        repo = match[2]
        line = f"{match[1]}@{COMMITS[repo]}"
        seen.add(repo)
    requirements.append(line)
if seen != COMMITS.keys():
    raise SystemExit("Upstream requirements did not contain all expected VCS dependencies")
path.write_text("\n".join(requirements) + "\n")
