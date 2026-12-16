"""Generate a formula only when all four release archives are available."""
import json
import re
import sys
from pathlib import Path

release = json.load(sys.stdin)
tag = release["tag_name"]
if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
    raise ValueError("Expected a stable semantic version")
assets = {asset["name"]: asset.get("digest") for asset in release["assets"]}
homepage = "https://github.com/__REPO__"
lines = [
    "class __CLASS__ < Formula",
    '  desc "Command-line utility for __BIN__"',
    f'  homepage "{homepage}"',
]
for system, target in [("macos", "darwin"), ("linux", "linux")]:
    lines.extend(["", f"  on_{system} do", "    if Hardware::CPU.arm?"])
    for arch in ("arm64", "amd64"):
        if arch == "amd64":
            lines.append("    else")
        name = f"__BIN___{tag[1:]}_{target}_{arch}.tar.gz"
        digest = assets.get(name)
        if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest or ""):
            raise ValueError(f"Missing archive or invalid digest: {name}")
        lines.extend([
            f'      url "{homepage}/releases/download/{tag}/{name}"',
            f'      sha256 "{digest[7:]}"',
        ])
    lines.extend(["    end", "  end"])
path = Path("Formula/__DIR__/__BIN__.rb")
path.parent.mkdir(parents=True, exist_ok=True)
path.write_text("\n".join(lines) + """

  def install
    bin.install "__BIN__"
  end

  test do
    assert_path_exists bin/"__BIN__"
  end
end
""")
