import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("candidate_verify", Path(__file__).with_name("v3-candidate-verify.py"))
v = importlib.util.module_from_spec(spec)
spec.loader.exec_module(v)

SOURCE = "a" * 40
HUB = "b" * 40


class CandidateTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.m = dict(schema=1, status="unsigned_ci_build_only", source_commit=SOURCE,
                      hub_wire_commit=HUB, signed=False, packaged=False,
                      release_published=False, test_results_attested=False,
                      executables=[])
        for name, (os_, arch) in v.TARGETS.items():
            raw = name.encode()
            (self.root / name).write_bytes(raw)
            self.m["executables"].append(dict(name=name, target=f"{os_}/{arch}",
                bytes=len(raw), sha256=hashlib.sha256(raw).hexdigest(),
                go_build_info=f"\tbuild\tvcs.revision={SOURCE}\n\tbuild\tvcs.modified=false\n\tbuild\tGOOS={os_}\n\tbuild\tGOARCH={arch}"))
        self.save()

    def save(self):
        (self.root / "manifest.json").write_text(json.dumps(self.m), encoding="utf-8")

    def rejected(self):
        with self.assertRaises(ValueError):
            v.verify(self.root, SOURCE, HUB)

    def test_valid(self):
        self.assertEqual(v.verify(self.root, SOURCE, HUB), self.m)

    def test_wrong_commit(self):
        with self.assertRaises(ValueError):
            v.verify(self.root, "c" * 40, HUB)

    def test_changed_executable(self):
        name = next(iter(v.TARGETS))
        (self.root / name).write_bytes(b"x" * len(name))
        self.rejected()

    def test_extra_file(self):
        (self.root / "other").write_bytes(b"x")
        self.rejected()

    def test_false_attestation(self):
        self.m["test_results_attested"] = True
        self.save()
        self.rejected()

    def test_duplicate_entry(self):
        self.m["executables"][1] = self.m["executables"][0]
        self.save()
        self.rejected()

    def test_wrong_target(self):
        self.m["executables"][0]["go_build_info"] = "invalid"
        self.save()
        self.rejected()

    def test_duplicate_json_key(self):
        path = self.root / "manifest.json"
        path.write_text('{"schema":1,' + path.read_text(encoding="utf-8")[1:], encoding="utf-8")
        self.rejected()


if __name__ == "__main__":
    unittest.main()
