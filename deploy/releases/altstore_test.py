#!/usr/bin/env python3
"""python3 deploy/releases/altstore_test.py"""
import os
import plistlib
import tempfile
import zipfile

from altstore import source

APP = os.path.join(os.path.dirname(os.path.abspath(__file__)), "../../apps/desktop/build/ios/Info.plist")

with open(APP, "rb") as f:
    info = plistlib.load(f)
info["CFBundleShortVersionString"] = info["CFBundleVersion"] = "1.2.0"
changelog = {
    "versions": [
        {
            "version": "1.2.0",
            "date": "2027-01-02",
            "actions": [{"component": "core", "text": "Update **both** devices."}],
            "entries": [
                {"component": "desktop", "text": "On Android, a thing."},
                {"component": "desktop", "text": "The Android and iPhone apps, [see](https://x.test)."},
                {"component": "core", "text": "Synced folders are faster."},
                {"component": "cli", "text": "A flag."},
            ],
        }
    ]
}
with tempfile.TemporaryDirectory() as d:
    ipa = os.path.join(d, "app.ipa")
    with zipfile.ZipFile(ipa, "w") as z:
        z.writestr("Payload/Halyard.app/Info.plist", plistlib.dumps(info, fmt=plistlib.FMT_BINARY))
    app = source(ipa, "https://x.test/v1.2.0/", changelog)["apps"][0]
    size = os.path.getsize(ipa)

v = app["versions"][0]
assert app["bundleIdentifier"] == "net.anorebel.halyard"
assert (v["version"], v["buildVersion"], v["date"], v["minOSVersion"], v["size"]) == ("1.2.0", "1.2.0", "2027-01-02", "16.4", size), v
assert v["downloadURL"] == "https://x.test/v1.2.0/app.ipa"
assert v["localizedDescription"] == "• Update both devices.\n• The Android and iPhone apps, see.", v["localizedDescription"]
assert set(app["appPermissions"]["privacy"]) == {"NSCameraUsageDescription", "NSLocalNetworkUsageDescription"}
print("ok")
