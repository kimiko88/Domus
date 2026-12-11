"""Unit tests for the dependency-light helpers in airplay_bridge.py."""

import asyncio
import importlib.util
import json
import os
from pathlib import Path
import sys
import tempfile
import types
import unittest


def load_bridge():
    # The bridge normally runs in the pyatv virtualenv. Stub only its imports so
    # these helper tests also run in the lightweight repository CI environment.
    pyatv = types.ModuleType("pyatv")
    pyatv.__path__ = []
    pyatv.scan = None

    const = types.ModuleType("pyatv.const")

    class Protocol:
        RAOP = "raop"

    const.Protocol = Protocol

    storage = types.ModuleType("pyatv.storage")
    storage.__path__ = []
    file_storage = types.ModuleType("pyatv.storage.file_storage")

    class FileStorage:
        def __init__(self, filename, loop):
            self.filename = filename
            self.loop = loop

        async def load(self):
            if os.path.exists(self.filename):
                json.loads(Path(self.filename).read_text(encoding="utf-8"))

        async def save(self):
            return None

    file_storage.FileStorage = FileStorage

    sys.modules.update({
        "pyatv": pyatv,
        "pyatv.const": const,
        "pyatv.storage": storage,
        "pyatv.storage.file_storage": file_storage,
    })

    path = Path(__file__).with_name("airplay_bridge.py")
    spec = importlib.util.spec_from_file_location("domus_airplay_bridge_tested", path)
    module = importlib.util.module_from_spec(spec)
    assert spec.loader is not None
    spec.loader.exec_module(module)
    return module


bridge = load_bridge()


class AirPlayBridgeHelperTests(unittest.TestCase):
    def test_parse_avahi_raop_hosts_deduplicates_and_filters(self):
        rows = [
            '=;eth0;IPv4;HomePod;_raop._tcp;local;homepod.local;192.168.1.11;7000;"am=AudioAccessory5,1"',
            '=;wlan0;IPv4;HomePod;_raop._tcp;local;homepod.local;192.168.1.11;7000;"am=AudioAccessory5,1"',
            '=;eth0;IPv6;HomePod;_raop._tcp;local;homepod.local;fe80::1234;7000;"am=AudioAccessory5,1"',
            '=;eth0;IPv4;Camera;_airplay._tcp;local;camera.local;192.168.1.12;7000;"model=AppleTV5,3"',
            '=;eth0;IPv4;Invalid;_raop._tcp;local;invalid.local;not-an-ip;7000;"am=Unknown"',
        ]
        self.assertEqual(
            ["192.168.1.11"],
            bridge.parse_avahi_raop_hosts("\\n".join(rows).encode("utf-8")),
        )

    def test_model_name_uses_pyatv_model_only_when_known(self):
        known = types.SimpleNamespace(
            device_info=types.SimpleNamespace(
                model=types.SimpleNamespace(name="HomePodMini"),
                model_str="HomePod Mini",
            )
        )
        unknown = types.SimpleNamespace(
            device_info=types.SimpleNamespace(
                model=types.SimpleNamespace(name="Unknown"),
                model_str="Unknown",
            )
        )
        self.assertEqual("HomePod Mini", bridge.model_name(known))
        self.assertEqual("", bridge.model_name(unknown))

    def test_storage_for_removes_only_zero_byte_file(self):
        with tempfile.TemporaryDirectory() as directory:
            filename = Path(directory) / "pyatv.conf"
            filename.write_bytes(b"")
            previous = os.environ.get("DOMUS_MEDIA_AIRPLAY_STORAGE")
            os.environ["DOMUS_MEDIA_AIRPLAY_STORAGE"] = str(filename)
            try:
                loop = asyncio.new_event_loop()
                try:
                    loaded = loop.run_until_complete(bridge.storage_for(loop))
                finally:
                    loop.close()
            finally:
                if previous is None:
                    os.environ.pop("DOMUS_MEDIA_AIRPLAY_STORAGE", None)
                else:
                    os.environ["DOMUS_MEDIA_AIRPLAY_STORAGE"] = previous
            self.assertEqual(str(filename), loaded.filename)
            self.assertFalse(filename.exists())

    def test_storage_for_preserves_nonempty_invalid_file(self):
        with tempfile.TemporaryDirectory() as directory:
            filename = Path(directory) / "pyatv.conf"
            filename.write_text("{broken", encoding="utf-8")
            previous = os.environ.get("DOMUS_MEDIA_AIRPLAY_STORAGE")
            os.environ["DOMUS_MEDIA_AIRPLAY_STORAGE"] = str(filename)
            try:
                loop = asyncio.new_event_loop()
                try:
                    with self.assertRaisesRegex(RuntimeError, "file was left unchanged"):
                        loop.run_until_complete(bridge.storage_for(loop))
                finally:
                    loop.close()
            finally:
                if previous is None:
                    os.environ.pop("DOMUS_MEDIA_AIRPLAY_STORAGE", None)
                else:
                    os.environ["DOMUS_MEDIA_AIRPLAY_STORAGE"] = previous
            self.assertEqual("{broken", filename.read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
