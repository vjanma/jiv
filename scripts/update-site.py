#!/usr/bin/env python3
"""Build jiv, run scripts/quickstart.sh in a clean directory, and splice the
HTML-escaped transcript into docs/site/index.html between the quickstart
markers. Same flow as scripts/update-readme.py, for the docs site.

    python3 scripts/update-site.py
"""
import html
import os
import re
import shutil
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
WORK = "/tmp/jiv-quickstart"
START = "<!-- quickstart-output-start -->"
END = "<!-- quickstart-output-end -->"


def main():
    subprocess.check_call(["go", "build", "-o", "bin/jiv", "./cmd/jiv"], cwd=ROOT)
    shutil.rmtree(WORK, ignore_errors=True)
    os.makedirs(WORK)
    env = dict(os.environ, WORK=WORK, JIV=os.path.join(ROOT, "bin", "jiv"))
    out = subprocess.run(["sh", os.path.join(ROOT, "scripts", "quickstart.sh")], cwd=WORK, env=env,
                         capture_output=True, text=True)
    transcript = out.stdout + out.stderr
    if out.returncode != 0:
        sys.stderr.write(transcript)
        sys.exit("quickstart failed with exit %d" % out.returncode)
    # Present the binary as plain `jiv` and hide the scratch paths.
    transcript = transcript.replace(os.path.join(ROOT, "bin", "jiv"), "jiv")
    transcript = transcript.replace(WORK, "/tmp/jiv-quickstart")
    block = ("%s\n<pre class=\"transcript\"><code>%s</code></pre>\n%s"
             % (START, html.escape(transcript.rstrip("\n") + "\n"), END))
    path = os.path.join(ROOT, "docs", "site", "index.html")
    page = open(path, encoding="utf-8").read()
    new = re.sub(re.escape(START) + r".*?" + re.escape(END), lambda m: block, page, flags=re.S)
    if new == page:
        sys.exit("markers not found in docs/site/index.html")
    open(path, "w", encoding="utf-8").write(new)
    print("docs/site/index.html quickstart transcript updated (%d lines)" % transcript.count("\n"))


if __name__ == "__main__":
    main()
