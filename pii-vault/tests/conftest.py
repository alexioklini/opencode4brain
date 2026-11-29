import re
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from pii_vault.engine import Engine, Finding  # noqa: E402
from pii_vault.vault import Store  # noqa: E402


class FakeDetector:
    """Finds what the test says is personal: {text: entity_type}. `full` only, unless listed in fast."""

    def __init__(self, known, fast=()):
        self.known = dict(known)
        self.fast = set(fast)
        self.calls = 0

    def analyze(self, text, mode):
        self.calls += 1
        found = []
        for value, entity_type in self.known.items():
            if mode == "fast" and entity_type not in self.fast:
                continue
            match = re.search(re.escape(value), text)
            if match:
                found.append(Finding(entity_type, value, 0.9, text[max(0, match.start() - 20):match.end() + 20]))
        return found


@pytest.fixture
def make_engine():
    def build(known, **options):
        options.setdefault("grace", 0.2)
        engine = Engine(Store(":memory:"), FakeDetector(known, options.pop("fast", ())), **options)
        engine.verify_reuse = True   # every masked text taken from the cache is masked afresh and compared
        return engine
    return build


@pytest.fixture(scope="session")
def detector():
    spacy = pytest.importorskip("spacy")
    for model in ("de_core_news_md", "en_core_web_md"):
        if not spacy.util.is_package(model):
            pytest.skip(f"spaCy model {model} is not installed")
    from pii_vault.detect import Detector
    return Detector()


@pytest.fixture
def real_engine(detector):
    engine = Engine(Store(":memory:"), detector, grace=0.2)
    engine.verify_reuse = True
    return engine
