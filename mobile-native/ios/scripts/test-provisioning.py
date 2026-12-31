#!/usr/bin/env python3
"""Synthetic profile checks: no Apple account, certificate or real profile."""
from datetime import datetime, timedelta, timezone
import importlib.util
import json
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("provisioning", Path(__file__).with_name("check-provisioning.py"))
checker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checker)
NOW = datetime(2026, 12, 25, tzinfo=timezone.utc)


def fixture():
    return {"CreationDate": NOW - timedelta(days=1), "ExpirationDate": NOW + timedelta(days=30),
            "Platform": ["iOS"], "TeamIdentifier": ["TESTTEAM01"], "ApplicationIdentifierPrefix": ["TESTPREFIX"],
            "Entitlements": {"application-identifier": "TESTPREFIX.fun.xcsave",
                             "com.apple.developer.team-identifier": "TESTTEAM01"}}


class ProvisioningTests(unittest.TestCase):
    def check(self, profile=None, **kwargs):
        return checker.validate_profile(profile or fixture(), now=NOW, **kwargs)

    def test_standard_does_not_require_multicast(self):
        self.assertTrue(self.check()["passed"])

    def test_lan_requires_real_boolean_grant(self):
        for value in (None, False, "true", 1):
            profile = fixture()
            profile["Entitlements"][checker.MULTICAST] = value
            self.assertFalse(self.check(profile, mode="lan")["passed"])

    def test_lan_with_multicast_passes(self):
        profile = fixture()
        profile["Entitlements"][checker.MULTICAST] = True
        self.assertTrue(self.check(profile, mode="lan", team_id="TESTTEAM01")["passed"])

    def test_lan_rejects_wildcard_even_with_multicast(self):
        profile = fixture()
        profile["Entitlements"][checker.MULTICAST] = True
        for pattern in ("TESTPREFIX.fun.*", "TESTPREFIX.*"):
            profile["Entitlements"]["application-identifier"] = pattern
            result = self.check(profile, mode="lan")
            self.assertFalse(result["passed"])
            self.assertIn("explicit_app_id_required", [error["code"] for error in result["errors"]])

    def test_expired_and_future_profiles_fail(self):
        profile = fixture()
        profile["ExpirationDate"] = NOW
        self.assertFalse(self.check(profile)["passed"])
        profile = fixture()
        profile["CreationDate"] = NOW + timedelta(seconds=1)
        self.assertFalse(self.check(profile)["passed"])

    def test_wrong_team_or_bundle_fails(self):
        self.assertFalse(self.check(team_id="OTHERTEAM")["passed"])
        self.assertFalse(self.check(bundle_id="fun.other")["passed"])
        profile = fixture()
        profile["Entitlements"]["com.apple.developer.team-identifier"] = "OTHERTEAM"
        self.assertFalse(self.check(profile)["passed"])

    def test_wildcard_is_anchored_and_single_suffix(self):
        profile = fixture()
        profile["Entitlements"]["application-identifier"] = "TESTPREFIX.fun.*"
        self.assertTrue(self.check(profile, bundle_id="fun.xcsave.activity")["passed"])
        self.assertFalse(self.check(profile, bundle_id="funny.xcsave")["passed"])
        for pattern in ("TESTPREFIX.fu*n.*", "TESTPREFIX.fun.xcsave*"):
            profile["Entitlements"]["application-identifier"] = pattern
            self.assertFalse(self.check(profile)["passed"])

    def test_app_prefix_platform_and_missing_entitlements_fail(self):
        profile = fixture()
        profile["ApplicationIdentifierPrefix"] = ["OTHERPREFIX"]
        self.assertFalse(self.check(profile)["passed"])
        profile = fixture()
        profile["Platform"] = ["macOS"]
        self.assertFalse(self.check(profile)["passed"])
        profile = fixture()
        profile.pop("Entitlements")
        self.assertFalse(self.check(profile)["passed"])

    def test_output_does_not_reveal_profile_identity(self):
        output = json.dumps(self.check(), ensure_ascii=False)
        for value in ("TESTTEAM01", "TESTPREFIX", "fun.xcsave", "application-identifier"):
            self.assertNotIn(value, output)
        self.assertFalse(self.check()["appleSignatureVerified"])
        self.assertFalse(self.check()["installationValidated"])


if __name__ == "__main__":
    unittest.main(verbosity=2)
