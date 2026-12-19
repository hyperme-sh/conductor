"""Contract tests for runtime publication channel tags."""

from pathlib import Path
import runpy
import tempfile
import unittest


CHECKER = runpy.run_path(str(Path(__file__).with_name("check-publish-channels.py")))


class PublishChannelTests(unittest.TestCase):
    def test_publish_job_forbids_channel_aliases(self):
        workflow = Path(__file__).resolve().parents[1] / "workflows" / "test.yml"
        text = workflow.read_text(encoding="utf-8")
        publish = text.split("publish-runtime:", 1)[1]
        self.assertIsNone(CHECKER["FORBIDDEN"].search(publish))
        self.assertIsNotNone(CHECKER["REQUIRED_LATEST"].search(publish))
        self.assertIsNotNone(CHECKER["REQUIRED_SHA_TAG"].search(publish))
        self.assertIsNotNone(CHECKER["REQUIRED_SHA_IMMUTABLE"].search(publish))

    def test_checker_requires_sha_rerun_guard(self):
        with tempfile.TemporaryDirectory() as directory:
            workflow = Path(directory) / "test.yml"
            workflow.write_text(
                "publish-runtime:\n"
                "  steps:\n"
                "    - run: |\n"
                "        sha_tag=\"$repository:sha-$GITHUB_SHA\"\n"
                "        docker push \"$sha_tag\"\n"
                "        docker push $repository:latest\n",
                encoding="utf-8",
            )
            self.assertEqual(CHECKER["check_workflow"](workflow), 1)

    def test_checker_rejects_combined_pull_and_inspect_capture(self):
        with tempfile.TemporaryDirectory() as directory:
            workflow = Path(directory) / "test.yml"
            workflow.write_text(
                "publish-runtime:\n"
                "  steps:\n"
                "    - run: |\n"
                "        sha_tag=\"$repository:sha-$GITHUB_SHA\"\n"
                "        if existing_id=$(docker pull \"$sha_tag\" && docker image inspect \"$sha_tag\" --format '{{.Id}}'); then\n"
                "          skipping sha push\n"
                "        fi\n"
                "        docker push $repository:latest\n",
                encoding="utf-8",
            )
            self.assertEqual(CHECKER["check_workflow"](workflow), 1)

    def test_checker_flags_forbidden_tags(self):
        with tempfile.TemporaryDirectory() as directory:
            workflow = Path(directory) / "test.yml"
            workflow.write_text(
                "publish-runtime:\n"
                "  steps:\n"
                "    - run: docker push $repository:test\n",
                encoding="utf-8",
            )
            self.assertEqual(CHECKER["check_workflow"](workflow), 1)


if __name__ == "__main__":
    unittest.main()