"""Collect dependency license files from the exact build, without local paths."""
import json
from pathlib import Path
import shutil
import subprocess
import sys

root = Path.cwd()
out = Path(sys.argv[1]) / "notices"
out.mkdir(parents=True, exist_ok=False)


def check(*args):
    return subprocess.check_output(args, text=True, encoding="utf8").strip()


def collect(folder, dest):
    dest.mkdir(parents=True, exist_ok=True)
    names = ("LICENSE", "NOTICE", "COPYING", "PATENTS", "UNLICENSE", "COPYRIGHT", "LICENCE")
    for path in sorted(folder.iterdir()):
        if path.is_file() and path.name.upper().startswith(names):
            shutil.copyfile(path, dest / path.name)
    if (folder / "LICENSES").is_dir():
        shutil.copytree(folder / "LICENSES", dest / "LICENSES")
    if folder.name.startswith("precis-"):
        shutil.copyfile(folder / "README.md", dest / "README.md")
        apache = next(folder.parent.glob("crc-catalog-*/LICENSES/Apache-2.0.txt"), None)
        if apache:
            shutil.copyfile(apache, dest / "LICENSE-APACHE")
    if not any(dest.iterdir()):
        print("No top-level license file for", dest.name)


go = Path(check("go", "env", "GOROOT"))
for name in ("LICENSE", "PATENTS"):
    if (go / name).is_file():
        shutil.copyfile(go / name, out / ("GO-" + name + ".txt"))
modules = check("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}", "./cmd/kite")
inventory = []
for line in sorted(set(modules.splitlines())):
    if not line:
        continue
    name, version, folder = line.split("|")
    if version:
        inventory.append(f"{name}  {version}")
        collect(Path(folder), out / "go" / (name.replace("/", "_") + "-" + version))
(out / "go-dependencies.txt").write_text("\n".join(inventory) + "\n", encoding="utf8")

rust = Path(check("rustc", "--print", "sysroot")) / "share/doc/rust"
for name in ("COPYRIGHT-library.html", "LICENSE-APACHE", "LICENSE-MIT"):
    if (rust / name).is_file():
        shutil.copyfile(rust / name, out / ("RUST-" + name))
target = next(s.split(": ")[1] for s in check("rustc", "-vV").splitlines() if s.startswith("host:"))
deps = json.loads(check("cargo", "metadata", "--locked", "--manifest-path", "native/Cargo.toml",
                        "--format-version", "1", "--filter-platform", target))
inventory = []
for crate in deps["packages"]:
    if not crate["source"]:
        continue
    folder = Path(crate["manifest_path"]).parent
    dest = out / "rust" / folder.name
    if crate["name"] == "asn1-rs-impl":
        folder = next(folder.parent.glob("asn1-rs-0.*"))
    collect(folder, dest)
    if crate["name"] == "aws-lc-sys":
        for i, license_file in enumerate(sorted((folder / "aws-lc").rglob("LICENSE"))):
            shutil.copyfile(license_file, dest / f"AWS-LC-{i}-LICENSE.txt")
    inventory.append("  ".join([crate["name"], crate["version"], crate["license"] or "see files"]))
(out / "rust-dependencies.txt").write_text("\n".join(sorted(inventory)) + "\n", encoding="utf8")
shutil.copyfile(root / "lab/fonts/OFL.txt", out / "Manrope-OFL.txt")
