#!/usr/bin/env python3
"""Writes the source file AltStore and SideStore read to install and update the
iPhone app: python3 deploy/releases/altstore.py APP.ipa URL_PREFIX CHANGELOG.json > altstore.json

They refuse an app that differs from its listing, so the version, iOS version
and permissions come from the .ipa itself.
"""
import json
import os
import plistlib
import re
import sys
import zipfile


def whats_new(changelog, version):
    """The release's changes for iPhones, as plain text."""
    entries = next((v for v in changelog["versions"] if v["version"] == version), {})
    lines = []
    for e in (entries.get("actions") or []) + (entries.get("entries") or []):
        t = e["text"]
        if e.get("component") not in ("desktop", "core"):
            continue
        # The iPhone app has no folder sync or sharing.
        if re.search(r"Android|\bsync|shared? folder", t, re.I) and not re.search(r"iPhone|iPad|iOS", t):
            continue
        t = re.sub(r"\[([^\]]+)\]\([^)]*\)", r"\1", t)
        lines.append("• " + re.sub(r"\*\*|`", "", t))
    return "\n".join(lines) or "Fixes and improvements."


def source(ipa, prefix, changelog):
    with zipfile.ZipFile(ipa) as z:
        name = next(n for n in z.namelist() if re.fullmatch(r"Payload/[^/]+\.app/Info\.plist", n))
        info = plistlib.loads(z.read(name))
    version = info["CFBundleShortVersionString"]
    date = next((v["date"] for v in changelog["versions"] if v["version"] == version), None)
    if not date:
        raise SystemExit(f"altstore.py: {version} is not in the changelog")
    icon = f"https://raw.githubusercontent.com/AnoRebel/halyard/v{version}/apps/desktop/build/ios/Assets.xcassets/AppIcon.appiconset/icon-1024.png"
    subtitle = "Encrypted file transfers that pick up where they stopped."
    site = "https://github.com/AnoRebel/halyard"
    return {
        "name": "Halyard",
        "subtitle": subtitle,
        "iconURL": icon,
        "website": site,
        "apps": [
            {
                "name": info["CFBundleDisplayName"],
                "bundleIdentifier": info["CFBundleIdentifier"],
                "developerName": "Halyard Contributors",
                "subtitle": subtitle,
                "localizedDescription": "Send files and text between your devices, encrypted from end to end, "
                "on your own network or over the internet.\n\n"
                "Nobody has tried this app on a real iPhone yet. Keep your originals until you have "
                f"checked what arrived, and tell us how it went: {site}/issues",
                "iconURL": icon,
                "category": "utilities",
                "versions": [
                    {
                        "version": version,
                        "buildVersion": info["CFBundleVersion"],
                        "date": date,
                        "localizedDescription": whats_new(changelog, version),
                        "downloadURL": prefix + os.path.basename(ipa),
                        "size": os.path.getsize(ipa),
                        "minOSVersion": info["MinimumOSVersion"],
                    }
                ],
                "appPermissions": {
                    "entitlements": [],  # the .ipa is unsigned, so it has none
                    "privacy": {k: v for k, v in info.items() if k.endswith("UsageDescription")},
                },
            }
        ],
        "news": [],
    }


if __name__ == "__main__":
    ipa, prefix, changelog = sys.argv[1:]
    with open(changelog, encoding="utf-8") as f:
        json.dump(source(ipa, prefix, json.load(f)), sys.stdout, ensure_ascii=False, indent=2)
    print()
