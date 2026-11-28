"""pii_check.py: the checks that compare clear values with cover values."""
import json
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "skills" / "pii-check" / "scripts"))
import pii_check as check  # noqa: E402

ACCESS = {"provider": "llmrouter", "models": {"haiku": "claude-haiku", "canto": "qwen-local"},
          "review_header": "attended", "base_url": "http://router/v1", "api_key": "k"}


def tool(name, call_input, output="", status="completed", error=""):
    return {"type": "tool", "name": name, "state": {"status": status, "input": call_input, "error": error,
                                                     "content": [{"type": "text", "text": output}]}}


def chat(*assistant_parts, user="Lies kunde.txt und schreibe eine Notiz.", model="haiku", outcome="succeeded"):
    messages = [{"type": "user", "text": user, "files": []}]
    for parts in assistant_parts:
        messages.append({"type": "assistant", "model": {"id": model, "providerID": "llmrouter"},
                         "finish": "stop", "content": parts if isinstance(parts, list) else [parts]})
    return {"info": {"id": "ses_1", "title": "Test", "outcome": outcome}, "messages": messages}


def router(policy=True, summary=None, replacements=(), findings=(), reachable=True):
    return {"reachable": reachable, "policy": {"pii_required": policy, "pii_model_instructions": True},
            "router_session": "router-1", "summary": summary, "replacements": list(replacements),
            "findings": list(findings), "candidates": [], "traces": [], "errors": [],
            "models": {"claude-haiku": {"is_local": False}, "qwen-local": {"is_local": True}}}


PAIRS = [{"surface": "Walburga Steinlechner", "cover": "Radegunde Quaschnig", "kind": "name", "count": 2},
         {"surface": "w.steinlechner@example.at", "cover": "r.quaschnig@example.at", "kind": "email", "count": 1}]
READ = tool("read", {"path": "kunde.txt"}, "Kundin: Walburga Steinlechner, w.steinlechner@example.at")


def codes(result):
    return [f["code"] for f in result["findings"]]


class ChecksTest(unittest.TestCase):
    def test_key_without_protection_is_critical_for_cloud_models_only(self):
        export = chat([READ, {"type": "text", "text": "Erledigt."}])
        result = check.analyse(export, router(policy=False), ACCESS)
        self.assertEqual(result["findings"][0]["code"], "KEIN_SCHUTZ")
        self.assertEqual(result["findings"][0]["severity"], "kritisch")
        self.assertIn("KLARTEXT_MUSTER", codes(result))
        local = check.analyse(chat([READ], model="canto"), router(policy=False), ACCESS)
        self.assertNotIn("KEIN_SCHUTZ", codes(local))

    def test_protected_key_without_a_pii_record_is_critical(self):
        result = check.analyse(chat([READ]), router(summary=None), ACCESS)
        self.assertIn("KEINE_SITZUNG", codes(result))

    def test_clean_chat_has_no_findings(self):
        export = chat([READ, {"type": "text", "text": "Die Kundin ist Walburga Steinlechner."},
                       tool("write", {"path": "notiz.txt", "content": "Walburga Steinlechner"})])
        result = check.analyse(export, router(summary={"funde": 2}, replacements=PAIRS), ACCESS)
        self.assertEqual(result["findings"], [])
        self.assertTrue(result["protected"])

    def test_cover_values_left_in_answer_tool_call_and_file(self):
        export = chat([READ,
                       tool("write", {"path": "notiz.txt", "content": "Kundin: Radegunde Quaschnig"}),
                       {"type": "text", "text": "Ich habe an r.quaschnig@example.at geschrieben."}],
                      [tool("read", {"path": "notiz.txt"}, "Kundin: Radegunde Quaschnig")])
        result = check.analyse(export, router(summary={"funde": 2}, replacements=PAIRS), ACCESS)
        found = {f["code"]: f for f in result["findings"]}
        self.assertEqual(found["DECKWERT_IM_WERKZEUG"]["severity"], "kritisch")
        self.assertIn("Walburga Steinlechner", found["DECKWERT_IM_WERKZEUG"]["detail"])
        self.assertEqual(found["DECKWERT_IN_ANTWORT"]["severity"], "hoch")
        self.assertIn("DECKWERT_IN_DATEN", found)
        self.assertEqual(result["findings"][0]["code"], "DECKWERT_IM_WERKZEUG")

    def test_detected_but_not_replaced_and_overlooked_values(self):
        output = "IBAN AT61 1904 3002 3457 3201, Tel. +43 662 889900, zweit@example.org, Walburga Steinlechner"
        export = chat([tool("read", {"path": "kunde.txt"}, output)])
        findings = [{"surface": "AT61 1904 3002 3457 3201", "kind": "iban", "cover": "", "action": "identity_unresolved", "source": "read"},
                    {"surface": "Walburga Steinlechner", "kind": "name", "cover": "Radegunde Quaschnig", "action": "replaced", "source": "read"},
                    {"surface": "Musterfirma", "kind": "name", "cover": "", "action": "user_false_positive", "source": "read"}]
        result = check.analyse(export, router(summary={"funde": 3}, replacements=PAIRS, findings=findings), ACCESS)
        found = {f["code"]: f for f in result["findings"]}
        self.assertIn("AT61 1904 3002 3457 3201", found["ERKANNT_NICHT_GEDECKT"]["detail"])
        self.assertNotIn("Musterfirma", found["ERKANNT_NICHT_GEDECKT"]["detail"])
        self.assertIn("Musterfirma", found["BEWUSST_FREIGEGEBEN"]["detail"])
        overlooked = found["NICHT_ERKANNT"]["detail"]
        self.assertIn("+43 662 889900", overlooked)
        self.assertIn("zweit@example.org", overlooked)
        self.assertNotIn("AT61", overlooked)

    def test_service_counters_become_findings(self):
        summary = {"durchgerutscht": 2, "deckwerteVerblieben": 1, "deckwerteKorrigiert": 1, "fehler": 3, "pruefungOffen": 4}
        result = check.analyse(chat([{"type": "text", "text": "ok"}]), router(summary=summary), ACCESS)
        self.assertEqual(codes(result)[:1], ["DURCHGERUTSCHT"])
        for code in ("DECKWERT_VERBLIEBEN", "DIENSTFEHLER", "PRUEFUNG_OFFEN"):
            self.assertIn(code, codes(result))

    def test_loops_failures_and_bad_endings(self):
        same = tool("grep", {"pattern": "Quaschnig"}, "", status="error", error="no matches")
        export = chat([same], [same], [same], [same], outcome="aborted")
        result = check.analyse(export, router(summary={"funde": 0}), ACCESS)
        found = {f["code"]: f for f in result["findings"]}
        self.assertIn("4-mal", found["SCHLEIFE"]["title"])
        self.assertIn("FEHLERSERIE", found)
        self.assertEqual(found["WERKZEUGFEHLER"]["severity"], "hoch")
        self.assertIn("AUSGANG", found)

    def test_a_second_run_does_not_review_the_first_review(self):
        export = chat([READ, {"type": "text", "text": "Fertig."}])
        export["messages"] += [
            {"type": "user", "text": "/pii-check", "files": []},
            {"type": "assistant", "model": {"id": "haiku", "providerID": "llmrouter"}, "finish": "stop",
             "content": [tool("bash", {"command": "python3 ~/.config/opencode/skills/pii-check/scripts/pii_check.py"},
                              "Deckwert Radegunde Quaschnig"), {"type": "text", "text": "Bericht: Radegunde Quaschnig"}]}]
        items = check.flatten(export)
        self.assertEqual([i["turn"] for i in items], [1, 1, 1])
        result = check.analyse(export, router(summary={"funde": 2}, replacements=PAIRS), ACCESS)
        self.assertEqual(result["findings"], [])

    def test_digest_and_report_keep_clear_values_apart(self):
        export = chat([READ])
        data = router(summary={"funde": 2, "ersetzungen": 2}, replacements=PAIRS)
        result = check.analyse(export, data, ACCESS)
        report = check.local_report(export, data, ACCESS, result, "ses_1")
        self.assertIn("| E1 | name | Walburga Steinlechner | Radegunde Quaschnig |", report)
        digest = check.model_digest(export, data, ACCESS, result, "ses_1", None)
        self.assertIn("- E1 [name] Radegunde Quaschnig", digest)
        self.assertNotIn("| E1 | name | Walburga", digest)

    def test_unreachable_router_is_reported_not_guessed(self):
        result = check.analyse(chat([READ]), router(reachable=False), ACCESS)
        self.assertEqual(codes(result)[0], "ROUTER_UNERREICHBAR")
        self.assertNotIn("KEIN_SCHUTZ", codes(result))


class ConfigTest(unittest.TestCase):
    def test_router_access_reads_opencode_json_with_comments_and_files(self):
        import tempfile
        root = Path(tempfile.mkdtemp())
        (root / "llmrouter.url").write_text("http://router.example/v1/\n", encoding="utf-8")
        (root / "llmrouter.key").write_text("lr-secret\n", encoding="utf-8")
        (root / "opencode.json").write_text('''{
          // comment with "quotes"
          "provider": { "llmrouter": { "options": { "baseURL": "{file:llmrouter.url}", "apiKey": "{file:llmrouter.key}",
            "headers": { "x-llmrouter-pii-review": "attended" } },
            "models": { "haiku": { "id": "claude-haiku" }, "plain": {} } } } }''', encoding="utf-8")
        access = check.router_access(root)
        self.assertEqual((access["provider"], access["base_url"], access["api_key"], access["review_header"]),
                         ("llmrouter", "http://router.example/v1", "lr-secret", "attended"))
        self.assertEqual(access["models"], {"haiku": "claude-haiku", "plain": "plain"})


if __name__ == "__main__":
    unittest.main()
