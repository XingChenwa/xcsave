#!/usr/bin/env python3
"""Preflight an Apple provisioning profile without printing its identifiers.

This is a structural/expiry/entitlement check, not Apple signature verification,
certificate validation or proof that a device can install a resulting app.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import plistlib
import re
import subprocess
import sys

MULTICAST = "com.apple.developer.networking.multicast"


def utc(value):
    if not isinstance(value, datetime):
        return None
    return value.replace(tzinfo=timezone.utc) if value.tzinfo is None else value.astimezone(timezone.utc)


def app_id_matches(pattern: str, bundle_id: str) -> bool:
    if pattern == "*":
        return True
    if pattern.endswith(".*") and "*" not in pattern[:-1]:
        return bundle_id.startswith(pattern[:-1]) and len(bundle_id) > len(pattern) - 1
    return pattern == bundle_id


def validate_profile(profile, bundle_id="fun.xcsave", team_id=None, mode="standard", now=None):
    now = utc(now or datetime.now(timezone.utc))
    errors = []
    checks = {}

    def check(name, passed, code, message):
        checks[name] = bool(passed)
        if not passed:
            errors.append({"code": code, "message": message})

    if not isinstance(profile, dict):
        return {"passed": False, "mode": mode, "checks": {},
                "errors": [{"code": "invalid_profile", "message": "描述文件内容不是有效字典。"}],
                "appleSignatureVerified": False, "installationValidated": False}
    entitlements = profile.get("Entitlements")
    entitlements = entitlements if isinstance(entitlements, dict) else {}
    expiration = utc(profile.get("ExpirationDate"))
    created = utc(profile.get("CreationDate"))
    check("notExpired", expiration is not None and expiration > now,
          "expired_or_missing_expiry", "描述文件已过期或没有有效到期时间，请重新生成。")
    check("creationValid", created is not None and created <= now,
          "invalid_creation_date", "描述文件创建时间无效，请检查系统时间和文件来源。")
    platforms = profile.get("Platform")
    check("iosPlatform", isinstance(platforms, list) and "iOS" in platforms,
          "wrong_platform", "需要适用于 iOS 的描述文件。")
    teams = profile.get("TeamIdentifier")
    teams = [value for value in teams if isinstance(value, str) and value] if isinstance(teams, list) else []
    entitlement_team = entitlements.get("com.apple.developer.team-identifier")
    check("teamConsistent", bool(teams) and entitlement_team in teams,
          "inconsistent_team", "描述文件中的 Team 信息不一致或缺失。")
    if team_id:
        check("requestedTeamMatches", team_id in teams and entitlement_team == team_id,
              "wrong_team", "描述文件不属于要求的 Apple Team。")
    app_id = entitlements.get("application-identifier")
    prefix, _, pattern = app_id.partition(".") if isinstance(app_id, str) else ("", "", "")
    prefixes = profile.get("ApplicationIdentifierPrefix")
    prefixes = prefixes if isinstance(prefixes, list) else []
    check("appIdentifierPrefixConsistent", bool(prefix) and prefix in prefixes,
          "invalid_app_prefix", "描述文件的 App ID 前缀不一致或缺失。")
    valid_bundle = re.fullmatch(r"[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+", bundle_id) is not None
    check("bundleMatches", valid_bundle and bool(pattern) and app_id_matches(pattern, bundle_id),
          "wrong_bundle", "描述文件的 App ID 不匹配要构建的 Bundle ID。")
    if mode == "lan":
        check("explicitAppIdentifier", valid_bundle and pattern == bundle_id,
              "explicit_app_id_required", "完整局域网模式需要为当前 Bundle ID 配置明确 App ID；不可使用通配描述文件。")
        check("multicastGranted", entitlements.get(MULTICAST) is True,
              "multicast_missing", "缺少 Multicast Networking。请在 Apple 开发者账号为此 App ID 获得授权，再生成新描述文件；源码声明不能补齐此权限。")
    return {"passed": not errors, "mode": mode, "checks": checks, "errors": errors,
            "appleSignatureVerified": False, "installationValidated": False}


def load_profile(path: Path, decoded: bool):
    if decoded:
        return plistlib.loads(path.read_bytes())
    if sys.platform != "darwin":
        raise ValueError(".mobileprovision 解码需要 Mac 的 security cms；本机仅可用 --decoded 检查已解码 plist。")
    result = subprocess.run(["security", "cms", "-D", "-i", str(path)], capture_output=True, check=False)
    if result.returncode != 0:
        # Do not echo stderr, which can contain profile paths or identifiers.
        raise ValueError("security cms 无法解码描述文件，请检查文件来源和格式。")
    return plistlib.loads(result.stdout)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", required=True, type=Path)
    parser.add_argument("--decoded", action="store_true", help="Input is an already decoded plist, not CMS.")
    parser.add_argument("--mode", choices=("standard", "lan"), default="standard")
    parser.add_argument("--bundle-id", default="fun.xcsave")
    parser.add_argument("--team-id", help="Optional expected Team ID; never included in output.")
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    try:
        result = validate_profile(load_profile(args.profile, args.decoded), args.bundle_id, args.team_id, args.mode)
    except (OSError, ValueError, plistlib.InvalidFileException):
        result = {"passed": False, "mode": args.mode, "checks": {},
                  "errors": [{"code": "decode_failed", "message": "无法读取或解码描述文件。在 Mac 使用原始 .mobileprovision；其他环境仅接受 --decoded plist。"}],
                  "appleSignatureVerified": False, "installationValidated": False}
    text = json.dumps(result, ensure_ascii=False, indent=2) + "\n"
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(text, encoding="utf-8")
    print(text, end="")
    raise SystemExit(0 if result["passed"] else 1)


if __name__ == "__main__":
    main()
