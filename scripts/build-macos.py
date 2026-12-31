"""Build the current xcsave release for macOS. Never changes a release number."""
import argparse
from hashlib import sha256
import json
import os
from pathlib import Path
import plistlib
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
import zipfile
import zlib

ROOT = Path(__file__).resolve().parents[1]
DESKTOP = ROOT / "desktop-wails"
MAC = DESKTOP / "build" / "darwin"
DIST = ROOT / "dist"
NATIVE = sys.platform == "darwin"
ARCHES = {"amd64": 0x01000007, "arm64": 0x0100000C}
EXECUTABLE = "xcsave.app/Contents/MacOS/xcsave"


def run(*args, cwd=DESKTOP, env=None):
    subprocess.run([str(a) for a in args], cwd=cwd, env=env, check=True)


def check(condition, reason):
    if not condition:
        raise ValueError(reason)


def check_info(info, release):
    expected = {
        "CFBundleName": "xcsave",
        "CFBundleExecutable": "xcsave",
        "CFBundleIdentifier": release["productIdentifier"],
        "CFBundlePackageType": "APPL",
        "CFBundleShortVersionString": release["version"],
        "CFBundleVersion": release["build"],
    }
    for name, value in expected.items():
        check(info.get(name) == value, "Incorrect " + name)
    check(any("xcsave" in item["CFBundleURLSchemes"] for item in info["CFBundleURLTypes"]),
          "Missing xcsave URL scheme")
    check(bool(info.get("NSLocalNetworkUsageDescription")), "Missing local network purpose")


def check_fat(data, release, info_plist=None, resources=None):
    # FAT_MAGIC followed by two fat_arch records. Confirm each slice is an
    # independent 64-bit executable for the architecture advertised by lipo.
    check(struct.unpack_from(">II", data) == (0xCAFEBABE, 2), "Expected Universal 2")
    found = set()
    uuids = set()
    regions = []
    for i in range(2):
        cpu, subtype, offset, size, align = struct.unpack_from(">IIIII", data, 8 + i * 20)
        check(align <= 30 and offset >= 48 and offset % (1 << align) == 0, "Invalid alignment")
        check(size > 32 and offset + size <= len(data), "Truncated architecture")
        check(all(end <= offset or start >= offset + size for start, end in regions), "Overlapping slices")
        regions.append((offset, offset + size))
        image = data[offset:offset + size]
        check(struct.unpack_from("<IIII", image) == (0xFEEDFACF, cpu, subtype, 2), "Invalid Mach-O")
        check(release["version"].encode() in image and release["build"].encode() in image,
              "Missing version or build")
        check(b"xcsave-ui-core" in image or b"\x00asm\x01\x00\x00\x00" in image, "Missing embedded Wasm")
        check_signature_identity(image, release["productIdentifier"], uuids, info_plist, resources)
        found.add(cpu)
    check(found == set(ARCHES.values()), "Both Apple silicon and Intel are required")


def check_signature_identity(image, identifier, uuids, info_plist=None, resources=None):
    """Check bundle identity in each slice; signature validation uses signing tools."""
    count = struct.unpack_from("<I", image, 16)[0]
    cursor = 32
    signature = None
    build_uuid = None
    for _ in range(count):
        command, size = struct.unpack_from("<II", image, cursor)
        check(size >= 8 and cursor + size <= len(image), "Invalid load command")
        if command == 0x1B:
            check(size == 24 and build_uuid is None, "Invalid executable UUID")
            build_uuid = image[cursor + 8:cursor + 24]
        if command == 0x1D:
            check(size == 16 and signature is None, "Invalid code signature command")
            offset, length = struct.unpack_from("<II", image, cursor + 8)
            check(offset + length <= len(image), "Truncated code signature")
            signature = image[offset:offset + length]
        cursor += size
    check(build_uuid and any(build_uuid) and build_uuid not in uuids, "Missing or reused executable UUID")
    uuids.add(build_uuid)
    check(signature is not None, "Missing bundle code signature")
    magic, length, count = struct.unpack_from(">III", signature)
    check(magic == 0xFADE0CC0 and length <= len(signature), "Invalid signature container")
    identities = []
    for index in range(count):
        kind, offset = struct.unpack_from(">II", signature, 12 + 8 * index)
        if kind != 0 and not 0x1000 <= kind <= 0x1005:
            continue
        magic, size = struct.unpack_from(">II", signature, offset)
        check(magic == 0xFADE0C02 and offset + size <= len(signature), "Invalid code directory")
        position = struct.unpack_from(">I", signature, offset + 20)[0]
        check(0 < position < size, "Invalid signing identifier offset")
        end = signature.find(b"\0", offset + position, offset + size)
        check(end >= 0, "Unterminated signing identifier")
        identities.append(signature[offset + position:end].decode("utf-8"))
        hash_offset, _, special, slots, code_limit = struct.unpack_from(">IIIII", signature, offset + 16)
        hash_size, hash_type, _, page_bits = struct.unpack_from(">4B", signature, offset + 36)
        check(hash_type == 2 and hash_size == 32, "Expected SHA-256 code directory")
        check(0 < page_bits <= 16 and code_limit <= len(image), "Invalid code coverage")
        page_size = 1 << page_bits
        check(slots == (code_limit + page_size - 1) // page_size, "Invalid code page count")
        check(hash_offset >= special * hash_size and hash_offset + slots * hash_size <= size,
              "Truncated code hashes")
        for slot in range(slots):
            actual = sha256(image[slot * page_size:min((slot + 1) * page_size, code_limit)]).digest()
            start = offset + hash_offset + slot * hash_size
            check(signature[start:start + hash_size] == actual, "Code page digest mismatch")
        for slot, content in ((1, info_plist), (3, resources)):
            if content is not None:
                check(special >= slot, "Missing sealed bundle metadata")
                start = offset + hash_offset - slot * hash_size
                check(signature[start:start + hash_size] == sha256(content).digest(), "Bundle metadata digest mismatch")
    check(identities and all(value == identifier for value in identities),
          "Incorrect code-signing identifier: " + repr(identities))


def verify(archive, release):
    with zipfile.ZipFile(archive) as z:
        check(z.testzip() is None, "Invalid ZIP checksum")
        check(all(p.startswith("xcsave.app/") and ".." not in p.split("/") for p in z.namelist()),
              "Unexpected archive member")
        check(len(z.namelist()) == len(set(z.namelist())), "Duplicate archive member")
        check(z.getinfo(EXECUTABLE).external_attr >> 16 & 0o111 == 0o111, "Missing execute permission")
        info = plistlib.loads(z.read("xcsave.app/Contents/Info.plist"))
        check_info(info, release)
        check("xcsave.app/Contents/_CodeSignature/CodeResources" in z.namelist(), "Missing sealed bundle resources")
        check_fat(z.read(EXECUTABLE), release, z.read("xcsave.app/Contents/Info.plist"),
                  z.read("xcsave.app/Contents/_CodeSignature/CodeResources"))
        sealed = plistlib.loads(z.read("xcsave.app/Contents/_CodeSignature/CodeResources"))["files2"]
        for name, declaration in sealed.items():
            check(".." not in name.split("/") and not name.startswith("/"), "Invalid sealed resource path")
            check(isinstance(declaration, dict) and "hash2" in declaration, "Expected SHA-256 resource hash")
            check(sha256(z.read("xcsave.app/Contents/" + name)).digest() == declaration["hash2"],
                  "Resource digest mismatch: " + name)
        icon = z.read("xcsave.app/Contents/Resources/" + info["CFBundleIconFile"] + ".icns")
        check(struct.unpack_from(">4sI", icon) == (b"icns", len(icon)), "Invalid icon")
    print("Verified Universal 2, bundle signing identifiers, UUIDs, Info.plist and permissions:", archive)


def make_zip(folder, output):
    # NTFS does not track the POSIX executable bit. Set it explicitly so
    # Archive Utility on a Mac can launch Contents/MacOS/xcsave.
    with zipfile.ZipFile(output, "x", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as z:
        for path in sorted(folder.rglob("*")):
            if path.is_dir():
                continue
            name = path.relative_to(folder.parent).as_posix()
            record = zipfile.ZipInfo.from_file(path, name)
            record.create_system = 3
            record.external_attr = (stat.S_IFREG | (0o755 if name == EXECUTABLE else 0o644)) << 16
            z.writestr(record, path.read_bytes(), compress_type=zipfile.ZIP_DEFLATED, compresslevel=6)


def build_bundle(tmp, release, identity, purego, rcodesign=None):
    bundle = tmp / "xcsave.app"
    binary = tmp / EXECUTABLE
    binary.parent.mkdir(parents=True)
    resources = bundle / "Contents/Resources"
    resources.mkdir()
    info = plistlib.loads((MAC / "Info.plist").read_bytes())
    check_info(info, release)
    shutil.copyfile(MAC / "Info.plist", bundle / "Contents/Info.plist")
    shutil.copyfile(MAC / "icons.icns", resources / "icons.icns")
    for src in ("LICENSE", "NOTICE"):
        shutil.copyfile(ROOT / src, resources / (src + ".txt"))
    for local in MAC.glob("*.lproj"):
        shutil.copytree(local, resources / local.name)
    minimum = info["LSMinimumSystemVersion"]
    parts = []
    for arch in ARCHES:
        env = dict(os.environ, GOOS="darwin", GOARCH=arch, CGO_ENABLED="0" if purego else "1",
                   MACOSX_DEPLOYMENT_TARGET=minimum)
        if not purego:
            for key in ("CGO_CFLAGS", "CGO_LDFLAGS"):
                env[key] = (env.get(key, "") + " -mmacosx-version-min=" + minimum).strip()
        part = tmp / arch
        tags = "production,purego" if purego else "production"
        run("go", "build", "-tags", tags, "-trimpath", "-buildvcs=false",
            "-ldflags=-w -s", "-o", part, ".", env=env)
        parts.append(part)
    if NATIVE:
        run("lipo", "-create", *parts, "-output", binary)
    else:
        run("wails3", "tool", "lipo", "-output", binary, "-input", parts[0], "-input", parts[1])
    binary.chmod(0o755)
    if NATIVE:
        flags = ["--options", "runtime", "--timestamp"] if identity else []
        run("codesign", "--force", "--sign", identity or "-", "--identifier", release["productIdentifier"], *flags, bundle)
        run("codesign", "--verify", "--strict", "--verbose=2", bundle)
        env = dict(os.environ, XCSAVE_DATA_DIR=str(tmp / "test-profile"))
        line = subprocess.check_output([binary, "-version"], text=True, env=env)
        check(line.startswith("xcsave v{} (build {},".format(release["version"], release["build"])),
              "Executable and bundle disagree")
        print(line.strip())
        run(binary, "-selftest", env=env)
    else:
        check(rcodesign, "Cross-builds require rcodesign to sign the bundle with its own identifier")
        run(rcodesign, "sign", "--timestamp-url", "none", bundle)
        # rcodesign 0.29's verifier rejects empty CMS slots in ad-hoc signatures.
        # Verify the CodeDirectory page and metadata hashes below; use codesign
        # --verify --strict on macOS for the native signing verification.
        check_fat(binary.read_bytes(), release, (bundle / "Contents/Info.plist").read_bytes(),
                  (bundle / "Contents/_CodeSignature/CodeResources").read_bytes())
        print("Cross-build with ad-hoc bundle signature. No Developer ID, notarization or native runtime check.")
    return bundle


def check_digest(path):
    digest = sha256(path.read_bytes()).hexdigest()
    expected = path.with_name(path.name + ".sha256").read_text(encoding="ascii").split()
    check(expected == [digest, path.name], "SHA-256 mismatch: " + str(path))


def verify_dmg(path):
    # This builder emits a single UDZO data fork, a block map, then koly.
    data = path.read_bytes()
    trailer = data[-512:]
    check(struct.unpack_from(">4sII", trailer) == (b"koly", 4, 512), "Missing UDIF trailer")
    start, size = struct.unpack_from(">QQ", trailer, 24)
    xml, length = struct.unpack_from(">QQ", trailer, 216)
    check(start == 0 and size == xml and xml + length == len(data) - 512, "Bad image ranges")
    check(zlib.crc32(data[:size]) == struct.unpack_from(">I", trailer, 88)[0], "Bad DMG data CRC")
    blocks = plistlib.loads(data[xml:xml + length])["resource-fork"]["blkx"]
    check(len(blocks) == 1 and blocks[0]["Data"][:4] == b"mish", "Unexpected DMG block map")
    if NATIVE:
        run("hdiutil", "verify", path.resolve())
    print("Verified UDIF trailer, data CRC and block map:", path)


def publish(artifact, target):
    digest = sha256(artifact.read_bytes()).hexdigest()
    with target.open("xb") as dst, artifact.open("rb") as src:
        shutil.copyfileobj(src, dst)
    check(sha256(target.read_bytes()).hexdigest() == digest, "Artifact copy failed")
    with target.with_name(target.name + ".sha256").open("x", encoding="ascii", newline="\n") as f:
        f.write(digest + "  " + target.name + "\n")
    print(target, target.stat().st_size, "bytes", digest)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--verify", type=Path, help="verify an existing universal ZIP or DMG")
    action.add_argument("--dmg", action="store_true", help="package the existing verified ZIP as a DMG")
    parser.add_argument("--purego", action="store_true", help="use purego even on macOS")
    parser.add_argument("--identity", help="Developer ID Application signing identity on the Mac")
    parser.add_argument("--rcodesign", default=os.environ.get("XCSAVE_RCODESIGN") or shutil.which("rcodesign"),
                        help="rcodesign executable for an ad-hoc signed cross-build")
    options = parser.parse_args()
    if options.dmg and (options.identity or options.purego):
        parser.error("--dmg preserves the existing app. Use --identity or --purego when building the ZIP.")
    run("node", "scripts/client-version.mjs", "--check", cwd=ROOT)
    release = json.loads((DESKTOP / "beta/channel.json").read_text(encoding="utf-8"))
    if options.verify:
        if options.verify.suffix.lower() == ".dmg":
            check_digest(options.verify)
            verify_dmg(options.verify)
        else:
            verify(options.verify, release)
        return
    if options.identity and not NATIVE:
        parser.error("--identity requires macOS")
    if not NATIVE and not options.dmg and not options.verify and not options.rcodesign:
        parser.error("Install rcodesign and pass --rcodesign or XCSAVE_RCODESIGN for a cross-build")
    DIST.mkdir(exist_ok=True)
    source = DIST / ("xcsave-v" + release["version"] + "-macos-universal.zip")
    target = source.with_suffix(".dmg") if options.dmg else source
    checksum = target.with_name(target.name + ".sha256")
    if target.exists() or checksum.exists():
        parser.error("Refusing to replace an existing release: " + str(target))
    if options.dmg:
        check_digest(source)
        verify(source, release)
        with tempfile.TemporaryDirectory(dir=DIST, prefix=".mac-dmg-") as stage:
            image = Path(stage) / target.name
            run("go", "run", "-mod=readonly", ".", source, image, cwd=ROOT / "scripts/macos-dmg")
            verify_dmg(image)
            publish(image, target)
        return
    frontend = DESKTOP / "frontend"
    npm = "npm.cmd" if os.name == "nt" else "npm"
    if not (frontend / "node_modules").is_dir():
        run(npm, "ci", cwd=frontend)
    run(npm, "run", "build", cwd=frontend)
    with tempfile.TemporaryDirectory(dir=DIST, prefix=".mac-build-") as stage:
        tmp = Path(stage)
        bundle = build_bundle(tmp, release, options.identity, options.purego or not NATIVE, options.rcodesign)
        archive = tmp / target.name
        make_zip(bundle, archive)
        verify(archive, release)
        publish(archive, target)


if __name__ == "__main__":
    main()
