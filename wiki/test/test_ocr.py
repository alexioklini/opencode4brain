"""Central OCR setting: refuse scans, or send them to a model behind the router."""
import base64
import json
import os
import shutil
import struct
import subprocess
import sys
import tempfile
import threading
import unittest
import zlib
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[1] / "skills" / "llm-wiki" / "scripts"
sys.path.insert(0, str(SCRIPTS))
import markitdown_convert as converter  # noqa: E402


def png(width: int = 40, height: int = 20) -> bytes:
    def chunk(tag: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)
    rows = b"".join(b"\x00" + b"\xff\xff\xff" * width for _ in range(height))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b""))


class Stub(BaseHTTPRequestHandler):
    seen: list[dict] = []

    def do_POST(self) -> None:  # noqa: N802
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        Stub.seen.append({"path": self.path, "auth": self.headers.get("Authorization"), "body": body})
        answer = json.dumps({"choices": [{"message": {"role": "assistant", "content": "Erkannter Text 4711"}}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(answer)))
        self.end_headers()
        self.wfile.write(answer)

    def log_message(self, *args) -> None:
        pass


class OcrTest(unittest.TestCase):
    def setUp(self) -> None:
        self.root = Path(tempfile.mkdtemp(prefix="wiki-ocr-")).resolve()
        self.registry = self.root / "llm-wiki.json"
        self.old = os.environ.get("LLM_WIKI_REGISTRY")
        os.environ["LLM_WIKI_REGISTRY"] = str(self.registry)
        self.image = self.root / "scan.png"
        self.image.write_bytes(png())

    def tearDown(self) -> None:
        if self.old is None:
            os.environ.pop("LLM_WIKI_REGISTRY", None)
        else:
            os.environ["LLM_WIKI_REGISTRY"] = self.old

    def configure(self, ocr) -> None:
        self.registry.write_text(json.dumps({"wikis": {}, "ocr": ocr} if ocr is not None else {"wikis": {}}),
                                 encoding="utf-8")

    def convert(self, source: Path) -> subprocess.CompletedProcess:
        return subprocess.run([sys.executable, str(SCRIPTS / "markitdown_convert.py"), str(source), "--json",
                               "--cache-dir", str(self.root / "cache")], capture_output=True, text=True,
                              env={**{key: value for key, value in os.environ.items() if key != "XDG_CONFIG_HOME"},
                                   "HOME": str(self.root), "USERPROFILE": str(self.root)})

    def test_default_and_unknown_modes_refuse(self) -> None:
        for ocr in (None, {}, {"mode": "reject", "model": "x"}, {"mode": "something"}, "router"):
            self.configure(ocr)
            self.assertEqual(converter.ocr_settings(), {"mode": "reject"}, ocr)
            self.assertEqual(converter.ocr_image_sources(), set())
        result = self.convert(self.image)
        self.assertEqual(result.returncode, 0, result.stderr)
        info = json.loads(result.stdout)
        self.assertEqual((info["converted"], info["reason"]), (False, "ocr-disabled"))

    def test_router_settings_resolve_files_and_environment(self) -> None:
        (self.root / "llmrouter.url").write_text("http://router.example/v1\n", encoding="utf-8")
        (self.root / "llmrouter.key").write_text("lr-secret\n", encoding="utf-8")
        self.configure({"mode": "Router", "model": "apple-vision-ocr", "max_pages": 12})
        settings = converter.ocr_settings()
        self.assertEqual((settings["mode"], settings["model"], settings["base_url"], settings["api_key"],
                          settings["max_pages"]),
                         ("router", "apple-vision-ocr", "http://router.example/v1", "lr-secret", 12))
        self.assertIn(".png", converter.ocr_image_sources())
        os.environ["WIKI_OCR_TEST_KEY"] = "from-env"
        self.configure({"mode": "router", "model": "m", "base_url": "http://x/v1", "api_key": "{env:WIKI_OCR_TEST_KEY}"})
        self.assertEqual(converter.ocr_settings()["api_key"], "from-env")
        os.environ.pop("WIKI_OCR_TEST_KEY")

    def test_router_without_a_model_is_an_error_not_a_guess(self) -> None:
        self.configure({"mode": "router", "base_url": "http://127.0.0.1:9/v1"})
        result = self.convert(self.image)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("ocr.model is missing", result.stderr)

    @unittest.skipUnless(shutil.which("uv"), "uv is needed to render pages")
    def test_image_goes_to_the_configured_model(self) -> None:
        Stub.seen = []
        server = HTTPServer(("127.0.0.1", 0), Stub)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            self.configure({"mode": "router", "model": "vision-x", "api_key": "lr-test",
                            "base_url": f"http://127.0.0.1:{server.server_port}/v1"})
            result = self.convert(self.image)
            self.assertEqual(result.returncode, 0, result.stderr)
            info = json.loads(result.stdout)
            self.assertEqual((info["kind"], info["ocr_model"], info["converted"]), ("ocr", "vision-x", True))
            self.assertIn("Erkannter Text 4711", Path(info["markdown"]).read_text(encoding="utf-8"))
            request = Stub.seen[0]
            self.assertEqual((request["path"], request["auth"], request["body"]["model"]),
                             ("/v1/chat/completions", "Bearer lr-test", "vision-x"))
            url = request["body"]["messages"][0]["content"][1]["image_url"]["url"]
            self.assertTrue(base64.b64decode(url.split(",", 1)[1]).startswith(b"\x89PNG"))
            again = json.loads(self.convert(self.image).stdout)
            self.assertTrue(again["cached"])
            self.assertEqual(len(Stub.seen), 1)
        finally:
            server.shutdown()


if __name__ == "__main__":
    unittest.main()
