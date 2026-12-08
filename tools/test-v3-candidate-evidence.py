import base64
import importlib.util
from datetime import datetime, timezone
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("evidence", Path(__file__).with_name("v3-candidate-evidence.py"))
v = importlib.util.module_from_spec(spec)
spec.loader.exec_module(v)
SOURCE, HUB = "a" * 40, "b" * 40
NOW = datetime(2026, 12, 8, tzinfo=timezone.utc)


class EvidenceTest(unittest.TestCase):
    def setUp(self):
        self.data = {}
        self.wire = f"repos/{v.OPENBAR}/contents/.github/workflows/v3-wire-contract.yml?ref={SOURCE}"
        self.data[self.wire] = dict(path=".github/workflows/v3-wire-contract.yml",
            encoding="base64", content=base64.b64encode(
                f"    repository: One-Piecs/longbridge-hub\n    ref: {HUB}\n".encode()).decode())
        for n, (repo, branch, workflow, names) in enumerate(v.GATES, 1):
            pin = HUB if n == 3 else SOURCE
            root = f"repos/{repo}/actions/runs/{n}"
            self.data[root] = dict(id=n, head_sha=pin, head_branch=branch,
                path=workflow, repository=dict(full_name=repo),
                head_repository=dict(full_name=repo), event="push",
                status="completed", conclusion="success", run_attempt=1)
            jobs = [dict(id=100*n+i, name=name, head_sha=pin, run_id=n, run_attempt=1,
                         status="completed", conclusion="success")
                    for i, name in enumerate(names)]
            self.data[root+"/attempts/1/jobs?per_page=100"] = dict(jobs=jobs, total_count=len(jobs))
        self.root = f"repos/{v.OPENBAR}/actions/runs/1"
        self.jobs = self.data[self.root+"/attempts/1/jobs?per_page=100"]
        self.a = dict(id=8, name="openbar-v3-unsigned-"+SOURCE, expired=False,
            digest="sha256:"+"c"*64, size_in_bytes=100, expires_at="2026-12-22T00:00:00Z",
            workflow_run=dict(id=1, head_sha=SOURCE, head_branch=v.GATES[0][1]))
        self.data[self.root+"/artifacts?per_page=100"] = dict(artifacts=[self.a], total_count=1)

    def collect(self):
        return v.collect(self.data.__getitem__, SOURCE, HUB, (1, 2, 3), NOW)

    def rejected(self):
        with self.assertRaises(ValueError):
            self.collect()

    def test_valid(self):
        r = self.collect()
        self.assertEqual(r["status"], "development_candidate_metadata_pass")
        self.assertFalse(r["release_authorized"])
        self.assertFalse(r["archive_download_verified"])
        self.assertEqual(sum(len(x["jobs"]) for x in r["runs"]), 10)

    def test_wrong_sha(self):
        self.data[self.root]["head_sha"] = HUB
        self.rejected()

    def test_wrong_producer(self):
        self.data[self.wire]["content"] = base64.b64encode(
            f"repository: One-Piecs/longbridge-hub\nref: {SOURCE}\n".encode()).decode()
        self.rejected()

    def test_missing_job(self):
        self.jobs["jobs"].pop()
        self.jobs["total_count"] -= 1
        self.rejected()

    def test_skipped_required_job(self):
        self.jobs["jobs"][0]["conclusion"] = "skipped"
        self.rejected()

    def test_wrong_attempt(self):
        self.jobs["jobs"][0]["run_attempt"] = 2
        self.rejected()

    def test_expired_artifact(self):
        self.a["expired"] = True
        self.rejected()

    def test_artifact_binding(self):
        self.a["workflow_run"]["head_sha"] = HUB
        self.rejected()

    def test_no_digest(self):
        self.a["digest"] = ""
        self.rejected()

    def test_incomplete_listing(self):
        self.jobs["total_count"] += 1
        self.rejected()


class UnifiedEvidenceTest(unittest.TestCase):
    def setUp(self):
        self.data = {}
        for workflow in (".github/workflows/v3-wire-contract.yml", ".github/workflows/v3-deployment-preflight.yml"):
            self.data[f"repos/{v.OPENBAR}/contents/{workflow}?ref={SOURCE}"] = dict(
                path=workflow, encoding="base64", content=base64.b64encode(
                    f"    repository: One-Piecs/longbridge-hub\n    ref: {HUB}\n".encode()).decode())
        for n, (repo, branch, workflow, names) in enumerate(v.UNIFIED_GATES, 1):
            pin = SOURCE if repo == v.OPENBAR else HUB
            root = f"repos/{repo}/actions/runs/{n}"
            self.data[root] = dict(id=n, head_sha=pin, head_branch=branch, path=workflow,
                repository=dict(full_name=repo), head_repository=dict(full_name=repo), event="push",
                status="completed", conclusion="success", run_attempt=1)
            jobs = [dict(id=100*n+i, name=name, head_sha=pin, run_id=n, run_attempt=1,
                         status="completed", conclusion="success") for i, name in enumerate(names)]
            self.data[root+"/attempts/1/jobs?per_page=100"] = dict(jobs=jobs, total_count=len(jobs))
            if n in (1,5):
                a = dict(id=1000+n, name="openbar-v3-unsigned-"+SOURCE if n==1 else "longbridge-hub-v3-alpha-candidates",
                    expired=False, digest="sha256:"+"c"*64, size_in_bytes=100, expires_at="2026-12-22T00:00:00Z",
                    workflow_run=dict(id=n, head_sha=pin, head_branch=branch))
                self.data[root+"/artifacts?per_page=100"] = dict(artifacts=[a], total_count=1)
    def collect(self):
        return v.collect(self.data.__getitem__, SOURCE, HUB, (1,2,3,4,5), NOW, unified=True)
    def test_all_gates(self):
        r=self.collect()
        self.assertEqual(r["required_jobs"],14)
        self.assertEqual(r["profile"],"unified")
        self.assertEqual(r["hub_artifact"]["id"],1005)
        self.assertFalse(r["release_authorized"])
    def test_restore_failure(self):
        self.data[f"repos/{v.HUB}/actions/runs/5/attempts/1/jobs?per_page=100"]["jobs"][1]["conclusion"]="failure"
        with self.assertRaises(ValueError):
            self.collect()
    def test_wrong_deployment_pin(self):
        self.data[f"repos/{v.OPENBAR}/contents/.github/workflows/v3-deployment-preflight.yml?ref={SOURCE}"]["content"]=base64.b64encode(
            f"repository: One-Piecs/longbridge-hub\nref: {SOURCE}\n".encode()).decode()
        with self.assertRaises(ValueError):
            self.collect()
    def test_wrong_hub_artifact(self):
        self.data[f"repos/{v.HUB}/actions/runs/5/artifacts?per_page=100"]["artifacts"][0]["workflow_run"]["head_sha"]=SOURCE
        with self.assertRaises(ValueError):
            self.collect()
    def test_legacy_receipt_refused(self):
        with self.assertRaises(ValueError):
            v.collect(self.data.__getitem__, SOURCE,HUB,(1,2,3),NOW,unified=True)


if __name__ == "__main__":
    unittest.main()
