"""Generate reference vectors; direct imports are exclusively Python stdlib."""

import argparse
import copy
import hashlib
import importlib
import json
import platform
import re
import sys
import tempfile
import unicodedata
from pathlib import Path


HT1 = "\u05d6\u05e7\u05d6\u05e7"
HT2 = "\u05d1\u05e7\u05d6\u05d1"
HT4 = "\u05e7 \u05d6\u05e7\u05d6"
HT5 = "\u05d6\u05e7"
HX = "\u05d7\u05e1\u05e8\u05e7"
GT1 = "\u03b6\u03bf\u03c1\u03b2\u03ac\u03ba"
GT1D = "\u03b6\u03bf\u03c1\u03b2\u03b1\u0301\u03ba"
GT1U = "\u0396\u039f\u03a1\u0392\u0386\u039a"
RT1 = "\u043b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"
RT1C = "\u041b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"
RT1S = "\u043b\u044e\u0301\u043c\u0435\u043d\u043f\u0440\u043e\u0431"
WID = "ws_" + "0" * 32
P3 = [["Lumen", HT1], ["Lumen probe", "\u05d8\u05e6\u05d8 " + HT1], ["Absentix", HX]]
FLOORS = {
    "sweep_text": 10, "nfc_sequence": 60, "sweep_control": 1,
    "contains_lock": 92, "detect_direction": 11, "check_locks": 12,
    "normalize": 12, "validate_string": 30, "normalized_pairs": 20,
    "prompt_block": 9, "py_json": 12, "rules_text": 7,
    "scan_list": 6, "scan_en": 10, "scan_he": 14, "scan_check": 6,
    "tool_make": 30, "tool_prepare": 25, "tool_check": 20, "tool_repair": 4,
}


def encoded(value):
    return (json.dumps(value, ensure_ascii=True, sort_keys=True,
                       separators=(",", ":"), allow_nan=False) + "\n").encode("ascii")


def body_text(value):
    text = json.dumps(value, ensure_ascii=False, sort_keys=True,
                      separators=(",", ":"), allow_nan=False)
    # Surrogate test inputs occur as JSON escapes inside body strings only.
    return "".join(f"\\u{ord(c):04x}" if unicodedata.category(c) == "Cs" else c for c in text)


def strings(value):
    if isinstance(value, str):
        yield value
    elif isinstance(value, dict):
        for key, item in value.items():
            yield from strings(key)
            yield from strings(item)
    elif isinstance(value, (list, tuple)):
        for item in value:
            yield from strings(item)


def no_float(value):
    assert not isinstance(value, float)
    if isinstance(value, dict):
        for item in value.values():
            no_float(item)
    elif isinstance(value, (list, tuple)):
        for item in value:
            no_float(item)


class Generator:
    def __init__(self, args):
        self.args = args
        self.kind, self.case = "setup", "import"
        self.ref = Path(args.ref).resolve()
        self.generator_sha = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
        sys.path.insert(0, str(self.ref / "api"))
        if args.phase == "adapter":
            sys.path.insert(0, str(self.ref / "mcp"))
            self.server = self.module("mordecai_mcp.server")
        else:
            self.scan = self.module("mordecai.stressing")
            assert self.scan._LISTS == {}
            self.ws = self.module("mordecai.wordsets")
            self.tw = self.module("mordecai.translation_work")
            self.routes_ws = self.module("mordecai.routes.wordsets")
            self.routes_tw = self.module("mordecai.routes.translation_work")
            self.module("mordecai.metering").record = lambda **kw: None
            self.scan.log_event = lambda **kw: None
            self.ws.create = self.create
            self.ws.resolve = self.resolve
        self.validation_error = importlib.import_module("pydantic").ValidationError
        for name, module in list(sys.modules.items()):
            if name == "mordecai" or name.startswith("mordecai.") or name.startswith("mordecai_mcp"):
                assert Path(module.__file__).resolve().is_relative_to(self.ref)
        self.records = []
        self.stored = {"job_id": "J1", "pairs": [["Lumen", HT1]]}
        self.created = None

    def module(self, name):
        module = importlib.import_module(name)
        assert Path(module.__file__).resolve().is_relative_to(self.ref)
        return module

    def expect(self, fn, *args, **kwargs):
        try:
            return {"ok": fn(*args, **kwargs)}
        except ValueError as exc:
            return {"raises": str(exc)}

    def header(self, kind, case, args, expected):
        return {
            "schema": "mordecai-vector/1", "python": "3.12.13", "unidata": "15.0.0",
            "source_commit": self.args.source_commit, "generator_sha256": self.generator_sha,
            "kind": kind, "id": case, "args": args, "expected": expected,
        }

    def add(self, kind, args, call):
        number = 1 + sum(r["kind"] == kind for r in self.records)
        case = f"{kind}-{number:03d}"
        self.kind, self.case = kind, case
        expected = call()
        self.records.append(self.header(kind, case, args, expected))

    def pure(self, kind, args, fn, *values, **kwargs):
        self.add(kind, args, lambda: self.expect(fn, *values, **kwargs))

    def with_lists(self, lists):
        directory = Path(tempfile.mkdtemp(dir="/tmp"))
        for item in lists:
            name = item["lang"] + "." + item["category"] + ".txt"
            assert Path(name).name == name
            (directory / name).write_text("\n".join(item["lines"]) + "\n", encoding="utf-8")
        self.scan.BLOCKLIST_DIR = directory
        self.scan.reload_lists()
        self.isolated()

    def isolated(self):
        assert Path(self.scan.BLOCKLIST_DIR).resolve().is_relative_to(Path("/tmp").resolve())

    def create(self, *, owner_key_id, job_id, entries, expires_in):
        self.ws.validate_string(job_id, limit=128)
        job = self.ws.normalize(job_id)
        self.ws.validate_string(job, limit=128)
        pairs = self.ws.normalized_pairs(entries)
        self.created = self.ws.ResolvedWordset(WID, 1, job, 1790000000 + expires_in, pairs, "")
        return self.created

    def resolve(self, wordset_id, *, owner_key_id, now=None):
        return self.ws.ResolvedWordset(WID, 1, self.stored["job_id"], 1790086400,
                                       self.ws.normalized_pairs(self.stored["pairs"]), "")

    def outcome(self, operation, body, stored, lists):
        self.with_lists(lists)
        self.isolated()
        self.stored = stored
        model = {"make": self.routes_ws.MakeWordsetIn,
                 "prepare": self.routes_tw.PrepareIn, "check": self.routes_tw.CheckIn}[operation]
        try:
            obj = json.loads(body)
        except json.JSONDecodeError:
            return {"error": {"code": "INVALID_ARGUMENTS", "status": 422}}
        try:
            req = model.model_validate(obj)
        except self.validation_error:
            return {"error": {"code": "INVALID_ARGUMENTS", "status": 422}}
        try:
            if operation == "make":
                result = self.routes_ws.make_wordset(req, {"id": 1, "policy": "strict"})
                return {"ok": {"job_id": result.job_id, "entry_count": result.entry_count,
                               "expires_in": req.expires_in, "pairs": self.created.pairs}}
            result = self.routes_tw._execute(req, {"id": 1, "policy": "strict"}, operation=operation)
            data = result.model_dump(mode="json")
            data.pop("wordset_id", None)
            data.pop("expires_at", None)
            return {"ok": data}
        except self.routes_tw.HTTPException as exc:
            code = "CONTENT_REJECTED" if operation == "make" and exc.status_code == 422 else exc.detail
            return {"error": {"code": code, "status": exc.status_code}}

    def tool(self, operation, body, stored=None, lists=None):
        stored = copy.deepcopy(stored if stored is not None else {"job_id": "J1", "pairs": P3})
        args = {"body": body if isinstance(body, str) else body_text(body),
                "stored": stored, "lists": copy.deepcopy(lists or [])}
        kind = {"make": "tool_make", "prepare": "tool_prepare", "check": "tool_check"}[operation]
        self.add(kind, args, lambda: self.outcome(operation, args["body"], stored, args["lists"]))

    def sweep_function(self, name):
        return {
            "nfc": lambda c: unicodedata.normalize("NFC", c),
            "nfkd": lambda c: unicodedata.normalize("NFKD", c), "lower": str.lower,
            "word": lambda c: re.fullmatch(r"\w", c) is not None, "space": str.isspace,
            "scan_he": self.scan._normalize_he, "unpoint": self.tw.unpoint,
            "hebrew_letter": self.tw._hebrew_letter,
            "nfc_acute": lambda c: unicodedata.normalize("NFC", c + "\u0301"),
            "nfc_hebrew": lambda c: unicodedata.normalize("NFC", "\u05d1" + c + "\u05bc"),
            "control": self.control,
        }[name]

    def control(self, char):
        try:
            self.ws.validate_string(char, limit=1, allow_empty=True)
        except ValueError as exc:
            if str(exc) != "control character":
                self.case = f"U+{ord(char):04X}"
                raise RuntimeError() from None
            return True
        return False

    def sweep(self, name):
        fn = self.sweep_function(name)
        digests = []
        for start in range(0, 0x110000, 4096):
            digest = hashlib.sha256()
            for cp in range(start, min(start + 4096, 0x110000)):
                if 0xD800 <= cp <= 0xDFFF:
                    continue
                self.case = f"{name}-U+{cp:04X}"
                value = fn(chr(cp))
                if isinstance(value, bool):
                    digest.update(b"1" if value else b"0")
                else:
                    data = value.encode("utf-8")
                    digest.update(len(data).to_bytes(4, "big"))
                    digest.update(data)
            digests.append(digest.hexdigest())
        assert len(digests) == 272
        return digests

    def sequences_and_strip(self):
        self.kind = "self-check"
        firsts = {}
        for cp in range(0x110000):
            self.case = f"duplicate-order-U+{cp:04X}"
            char = chr(cp)
            assert unicodedata.normalize("NFC", char).strip() == unicodedata.normalize("NFC", char.strip())
            decomposition = unicodedata.decomposition(char).split()
            if decomposition and not decomposition[0].startswith("<"):
                parts = [chr(int(x, 16)) for x in decomposition]
                if len(parts) == 2:
                    assert not any(c.isspace() for c in parts)
                if len(parts) == 2 and unicodedata.combining(parts[1]) == 0 and unicodedata.normalize("NFC", "".join(parts)) == char:
                    b, a = parts[1], parts[0]
                    firsts[b] = min(a, firsts.get(b, a))
        texts = ["a\u0dcf\u0300",
                 "\u034f\u035dA\u036ea\u0595\u033f\u0dcf\u0340\u05b9\u05af\u0369\u1118x\u05ae\u035a\u113bK\u1107\u0327\u1128\u11a9\u0593\u05d4\u05e2lb\u05a1\u1167"]
        for b, a in sorted(firsts.items()):
            texts.extend(["a" + b + "\u0300", a + b + "\u0300", a + "\u0301" + b, b + "\u0301"])
        for text in texts:
            self.add("nfc_sequence", {"text": text}, lambda text=text: {"ok": {
                "nfc": unicodedata.normalize("NFC", text), "nfkd": unicodedata.normalize("NFKD", text)}})

    def lock_cases(self):
        triples = []
        for k in range(6):
            triples.append(("\u05d5" * k + HT1, HT1, "he"))
        triples.extend([(p + HT1, HT1, "he") for p in ["\u05d5\u05d1\u05d4\u05db", "\u05d5\u05d1\u05d4\u05db\u05dc"]])
        triples.extend([(text, HT2, "he") for text in [HT2, "\u05d1" + HT2, "\u05d1" * 4 + HT2,
                        "\u05d1" * 5 + "\u05e7\u05d6\u05d1", "\u05d1" * 6 + "\u05e7\u05d6\u05d1"]])
        triples.extend([("\u05d5" + HT4, HT4, "he"), (HT4, HT4, "he"), ("\u05d5" + HT5, HT5, "he")])
        for first in ["\u05f0", "\u05f1", "\u05f2", "\u05ef"]:
            triples.append(("\u05d5" + first + "\u05d6", first + "\u05d6", "he"))
        triples.append(("\u05d5\u05d6\u05f3\u05e7", "\u05d6\u05f3\u05e7", "he"))
        for mark in ["\u05bf", "\u05bd", "\u05c7", "\u05c6", "\u05c0"]:
            triples.append((HT1[0] + mark + HT1[1:], HT1, "he"))
        triples.append((HT1 + "\u05c3", HT1, "he"))
        for before in ["\u0301", "\u05b0", "1", "\u0661", "\u00b2", "\u216b", "\u00bd", "\u05d0", "\u0627", "\u4e00", "\U0001f600", "\U0001d400", "\u200d", "\u00a0", "_"]:
            triples.append((before + "Zorvak", "Zorvak", "en"))
        triples.extend([("Zorvak" + after, "Zorvak", "en") for after in ["\u0301", "1", "_"]])
        triples.extend([(text, term, "en") for text, term in [
            ("Lumenprobe\u0301", "Lumenprobe"), ("x \U0001d400\U0001d401 y", "\U0001d400\U0001d401"),
            ("\u0130stanbulx", "i\u0307stanbulx"), ("\u0130x", "\u0130x"), ("\u0130x", "ix"),
            ("\u039f\u0394\u039f\u03a3", "\u03bf\u03b4\u03bf\u03c2"), ("\u039f\u0394\u039f\u03a3", "\u03bf\u03b4\u03bf\u03c3"),
            ("STRASSE", "stra\u00dfe"), ("\u1e9e", "\u00df"), ("\u212aorvak", "korvak"),
            ("axb", "a.b"), ("a.b", "a.b"), ("(x)", "(x)"), ("aab", "a+b"), ("^x$", "^x$"),
            ("Zorvak\nBlint", "Zorvak"), ("Blint\nquor", "Blint quor"), ("\u1100\u1161", "\uac00")]])
        triples.extend([(text, term, "he") for text, term in [
            ("\ufb2a\u05d6\u05e7", "\u05e9\u05d6\u05e7"), ("\ufb4b\u05d6", "\u05d5\u05d6"),
            ("\ufb21\u05d6", "\u05d0\u05d6"), ("\ufb4f", "\u05d0\u05dc")]])
        for term in ["\u00a0", "\u3000", "", " ", "\u05b0", "\u05b0 \u05b1"]:
            for text in ["", " ", "unrelated"]:
                for lang in ["en", "he"]:
                    triples.append((text, term, lang))
        triples.extend([(GT1, GT1D, "el"), (GT1D, GT1, "el"), (GT1, GT1U, "el"),
                        (GT1U, GT1, "el"), (GT1, GT1, "el"), (RT1, RT1C, "ru"),
                        (RT1, RT1S, "ru"), (RT1S, RT1, "ru"), ("x " + RT1 + " y", RT1, "ru"),
                        (RT1, RT1, "ru"), ("\u05d5" + HT1, HT1, "xx"), ("ZORVAK", "zorvak", "en-us")])
        for text, term, lang in triples:
            self.pure("contains_lock", {"text": text, "term": term, "language": lang}, self.tw.contains_lock, text, term, language=lang)
        for text in ["Lumenprobe", HT1, "\u05b0", "\u0590", "\u05ff", "\ufb2a", "", "abc \u05d0", "\u0627", "\u058f", "\u0600"]:
            self.pure("detect_direction", {"text": text}, self.tw.detect_direction, text)
        checks = [("Lumen probe Lumen", "\u05d8\u05e6\u05d8 " + HT1, P3, "en2he"),
                  ("\u05d8\u05e6\u05d8 " + HT1, "LUMEN PROBE", P3, "he2en"),
                  ("Lumen", "", P3, "en2he"), ("Unrelated", "", P3, "en2he"),
                  ("Lumen", (HT1 + " ") * 3, P3, "en2he"), ("Lumen", "\u05d5\u05d4" + HT1, P3, "en2he")]
        for term in ["\u05b0", "\u05b0 \u05b1"]:
            for translation in ["", " ", "unrelated"]:
                checks.append(("Lumen", translation, [["Lumen", term]], "en2he"))
        checks.append(("Lumen", HT1, P3, "auto"))
        pairs100 = [["Lumen" + self.letters(i, False), self.letters(i, True)] for i in range(100)]
        checks.append((" ".join(p[0] for i, p in enumerate(pairs100) if i % 3 == 0),
                       " ".join(p[1] for i, p in enumerate(pairs100) if i % 2 == 0), pairs100, "en2he"))
        for source, translation, pairs, direction in checks:
            self.pure("check_locks", {"source": source, "translation": translation, "pairs": pairs, "direction": direction},
                      self.tw.check_locks, source, translation, pairs=tuple(map(tuple, pairs)), direction=direction)

    @staticmethod
    def letters(index, hebrew):
        alphabet = "\u05d0\u05d1\u05d2\u05d3\u05d4\u05d5\u05d6\u05d7\u05d8\u05d9\u05db\u05dc\u05de\u05e0\u05e1\u05e2\u05e4\u05e6\u05e7\u05e8\u05e9\u05ea" if hebrew else "abcdefghijklmnopqrstuvwxyz"
        return "".join(alphabet[(index // len(alphabet) ** power) % len(alphabet)] for power in (2, 1, 0))

    def pairs(self, count):
        return [["Lumen" + self.letters(i, False), HT1 + self.letters(i, True)] for i in range(count)]

    def aggregate(self, extra=0):
        pairs = [["\U0001d400" * 196 + f"{i:04d}", HT1 * 49 + self.letters(i, True) + "\u05d6"] for i in range(40)]
        pairs[-1][1] += "\u05d6" * extra
        return pairs

    def wordset_cases(self):
        for value in [" \u00a0x\u3000", "e\u0301", "\u2028x\u2029", "\x1cx\x1f", "\u0085x", "\u200bx", "\u1680x", "\u1100\u1161", "\u212b", "\ufb2a", "\u0958", ""]:
            self.pure("normalize", {"value": value}, self.ws.normalize, value)
        for limit in [2000, 256, 512, 128]:
            for size in [limit, limit + 1]:
                value = "\U0001d400" * size
                self.pure("validate_string", {"value": value, "limit": limit, "allow_empty": False}, self.ws.validate_string, value, limit=limit)
        for allow, values in [(False, ["", " ", "\u00a0", "\u2028", "\u3000", "\u1680", "\u0085", "\x1c", "\u200b", " \u200b", "a\x1c", "\u180e", "\ufeff", "\u00ad", "\U000e0001", "a\tb", "a\nb", "Lumen", HT1]), (True, ["", " ", "\u200b"])]:
            for value in values:
                self.pure("validate_string", {"value": value, "limit": 2000, "allow_empty": allow}, self.ws.validate_string, value, limit=2000, allow_empty=allow)
        pair_cases = [self.pairs(n) for n in [0, 1, 100, 101]]
        for first, second in [("Lumen", "LUMEN"), ("Cafe\u0301", "Caf\u00e9"), ("  Lumen ", "Lumen"), ("\u0130x", "i\u0307x"), ("\u039f\u0394\u039f\u03a3", "\u03bf\u03b4\u03bf\u03c2"), ("\u00df", "SS")]:
            pair_cases.append([[first, HT1], [second, HT2]])
        pair_cases.extend([[["Lumen", HT1], ["Zorvak", HT1]],
                           [["Lumen", "\u05d2\u05bc\u05b8\u05e9\u05c1\u05d5\u05b9\u05e9\u05c1"], ["Zorvak", "\u05d2\u05e9\u05d5\u05e9"]],
                           self.aggregate(), self.aggregate(1), [["  " + "a" * 256, HT1]],
                           [["\u0958" * 256, HT1]], [["   ", HT1]], [["Lumen", ""]],
                           [["Lumen", "\u200b"]], [["Lumen", "\u05b0"]]])
        for pairs in pair_cases:
            self.pure("normalized_pairs", {"pairs": pairs}, self.ws.normalized_pairs, pairs)
        for value in ['"', "\\", "<>&", "`", "\U0001f600", "\u2028", "\u007f", "\u05d6\u05b8\u05e7"]:
            for direction in ["en2he", "he2en"]:
                pairs = [[value, HT1]]
                resolved = self.ws.ResolvedWordset(WID, 1, "J1", 0, tuple(map(tuple, pairs)), "")
                self.pure("prompt_block", {"pairs": pairs, "direction": direction}, self.ws.prompt_block, resolved, direction=direction)
        resolved = self.ws.ResolvedWordset(WID, 1, "J1", 0, tuple(map(tuple, P3)), "")
        self.pure("prompt_block", {"pairs": P3, "direction": "auto"}, self.ws.prompt_block, resolved, direction="auto")
        values = [{key: key for key in ["B", "a", "_", "\u05d0", "\U0001f600", "\uffff", "A\u0301"]},
                  {"a": [1, {"b": [None, True, "x"]}]}, True, False, None, 0, -1, 2**53 + 1,
                  "\b\f\n\r\t\x01\x7f/", {}, [], ["Lumen", HT1]]
        for value in values:
            self.pure("py_json", {"value": value}, json.dumps, value, ensure_ascii=True, sort_keys=True, separators=(",", ":"))
        for direction, niqqud in [(d, n) for d in ["en2he", "he2en"] for n in [False, True]] + [(d, True) for d in ["EN2HE", "auto", ""]]:
            self.pure("rules_text", {"direction": direction, "output_niqqud": niqqud}, self.tw.rules_text, direction=direction, output_niqqud=niqqud)

    def scan_cases(self):
        load_cases = [("en", ["# c", "", "  ZORVAK  ", "Blint Quor", "\u0130x"]),
                      ("he", ["\u05d6\u05b8\u05e7\u05d6\u05e7", "\u05d0\u05be\u05d1", "\ufb2a\u05d6\u05e7", "  # x"]),
                      ("en", ["# c", ""]), ("en", ["\ufeffZorvak"]),
                      ("en", ["Zorvak\vBlint quor"]), ("he", [HT1 + "\u2028" + HT2])]
        for lang, lines in load_cases:
            args = {"lang": lang, "category": "synthetic", "lines": lines}
            def load(args=args):
                self.with_lists([args])
                self.isolated()
                return {"ok": self.scan._LISTS.get((args["lang"], args["category"]))}
            self.add("scan_list", args, load)
        terms = ["zorvak", "blint quor", "x.y"]
        for text in ["Zorvak!", "zorvaks", "ZORVAK", "_zorvak", "x.y", "xzy", "blint  quor", "blint quor", "zorvak\u0301", "\u05d0zorvak"]:
            self.add("scan_en", {"text": text, "terms": terms},
                     lambda text=text: self.scan_outcome(self.scan._scan_english, text, terms))
        terms = [self.scan._normalize_he(t) for t in [HT1, HT2, HT5]]
        for text in [HT1, "\u05d5" + HT1, "\u05d5\u05d1\u05d4\u05db" + HT1, "\u05d5\u05d1\u05d4\u05db\u05dc" + HT1,
                     "\u05d5" + HT2, "\u05d6\u05b8\u05e7\u05d6\u05e7", "\ufb2a" + HT1, "x\u05be" + HT1,
                     HT1 + "\u05f3", "\u05d5" + HT5, "\u05d5\u05d6", "x\u2014" + HT1, "", HT2]:
            self.add("scan_he", {"text": text, "terms": terms},
                     lambda text=text: self.scan_outcome(self.scan._scan_hebrew, text, terms))
        lists = [{"lang": "en", "category": "catA", "lines": ["zorvak"]}, {"lang": "he", "category": "catB", "lines": [HT1]}]
        for text in ["Zorvak", HT1, "\u05d0 Zorvak \u05d1", "", "Lumenprobe", "zorvake\u0301"]:
            use_lists = lists if text != "zorvake\u0301" else [{"lang": "en", "category": "catA", "lines": ["zorvak\u00e9"]}]
            def check(text=text, use_lists=use_lists):
                self.with_lists(use_lists)
                self.isolated()
                return {"ok": self.scan.check(text, policy="strict").rejected}
            self.add("scan_check", {"text": text, "lists": use_lists}, check)

    def scan_outcome(self, fn, text, terms):
        self.with_lists([])
        self.isolated()
        return self.expect(fn, text, terms)

    def make_cases(self):
        base = {"job_id": "J1", "entries": [{"en": "Lumen", "he": HT1}]}
        self.tool("make", base)
        self.tool("make", dict(base, entries=[{"en": a, "he": b} for a, b in self.pairs(100)]))
        self.tool("make", dict(base, job_id=" J1 "))
        self.tool("make", dict(base, entries=[{"en": "Lumen", "he": "\u05d6\u05b8\u05e7\u05d6\u05e7"}, {"en": "Zorvak", "he": HT1}]))
        for expiry in [60, 604800, 59, 604801, 86400.0, True, "86400", None]:
            self.tool("make", dict(base, expires_in=expiry))
        for correlation in ["", " x "]:
            self.tool("make", dict(base, correlation_id=correlation))
        for extra in [0, 1]:
            self.tool("make", dict(base, entries=[{"en": a, "he": b} for a, b in self.aggregate(extra)]))
        for job in ["", "   ", "a" * 129, "\u200b", 1]:
            self.tool("make", dict(base, job_id=job))
        self.tool("make", {"entries": base["entries"]})
        self.tool("make", dict(base, entries=[]))
        self.tool("make", dict(base, entries=[{"en": a, "he": b} for a, b in self.pairs(101)]))
        self.tool("make", dict(base, entries=[{"en": "Lumen"}]))
        self.tool("make", dict(base, entries=[dict(base["entries"][0], extra="x")]))
        self.tool("make", dict(base, extra="x"))
        for en, he in [("a" * 257, HT1), ("Lumen", "\u05d6" * 513), ("\u0958" * 256, HT1)]:
            self.tool("make", dict(base, entries=[{"en": en, "he": he}]))
        for first, second in [("Lumen", "LUMEN"), ("  Lumen ", "Lumen"), ("Cafe\u0301", "Caf\u00e9"), ("\u0130x", "i\u0307x")]:
            self.tool("make", dict(base, entries=[{"en": first, "he": HT1}, {"en": second, "he": HT2}]))
        self.tool("make", dict(base, entries=[{"en": "Lumen", "he": HT1}, {"en": "Zorvak", "he": HT1}]))
        self.tool("make", '{"job_id":"J1","entries":[{"en":"\\ud800","he":"x"}]}')
        self.tool("make", [])
        self.tool("make", "{")
        lists = [{"lang": "en", "category": "synthetic", "lines": ["zorvak"]}, {"lang": "he", "category": "synthetic", "lines": [HT1]}]
        for patch in [{"job_id": "Zorvak"}, {"correlation_id": "Zorvak"}, {"entries": [{"en": "Zorvak", "he": HT2}]}, {"entries": [{"en": "Lumen", "he": HT1}]}]:
            self.tool("make", dict(base, **patch), lists=lists)
        self.tool("make", dict(base, job_id="zorvake\u0301"), lists=[{"lang": "en", "category": "synthetic", "lines": ["zorvak\u00e9"]}])

    def work_cases(self):
        prepare = {"wordset_id": WID, "text": "Lumen probe", "direction": "en2he"}
        for direction in ["en2he", "he2en"]:
            for niqqud in [True, False]:
                self.tool("prepare", dict(prepare, direction=direction, output_niqqud=niqqud))
        for text in [HT1, "\u05b0"]:
            self.tool("prepare", dict(prepare, text=text, direction="auto"))
        for patch in [{"context": None, "domain": None}, {"context": "Lumen", "domain": "J1"},
                      {"correlation_id": " x "}, {"text": " x e\u0301 "}, {"text": "\U0001d400" * 2000}]:
            self.tool("prepare", dict(prepare, **patch))
        for patch in [{"text": ""}, {"text": " "}, {"text": "x" * 2001}, {"text": "\u0958" * 1001},
                      {"text": "\u200b"}, {"text": "\ud800"}, {"context": "\ud800"}, {"direction": "AUTO"},
                      {"output_niqqud": "true"}, {"output_niqqud": 1}, {"model": "x"}, {"wordset_id": "bad"},
                      {"domain": "x" * 129}, {"correlation_id": "x" * 513}, {"text": None}, {"text": 1}]:
            self.tool("prepare", dict(prepare, **patch))
        self.tool("prepare", "{")
        self.tool("prepare", [])
        self.tool("prepare", {"text": "Lumen"})
        self.tool("prepare", '{"wordset_id":"' + WID + '","text":"a","text":"b"}')
        en_list = [{"lang": "en", "category": "synthetic", "lines": ["zorvak"]}]
        for field in ["text", "context", "domain", "correlation_id"]:
            self.tool("prepare", dict(prepare, **{field: "Zorvak"}), lists=en_list)
        self.tool("prepare", prepare, stored={"job_id": "J1", "pairs": [["Zorvak", HT2]]}, lists=en_list)
        self.tool("prepare", prepare, stored={"job_id": "J1", "pairs": [["Lumen", HT1]]}, lists=[{"lang": "he", "category": "synthetic", "lines": [HT1]}])
        self.tool("prepare", dict(prepare, text="zorvake\u0301"), lists=[{"lang": "en", "category": "synthetic", "lines": ["zorvak\u00e9"]}])
        for direction in ["en2he", "he2en"]:
            for source in ["Lumen probe Lumen", "Unrelated", HT1, "\u05d8\u05e6\u05d8 " + HT1]:
                for translation in ["", " ", HT1, "LUMEN PROBE"]:
                    self.tool("check", {"wordset_id": WID, "text": source, "translation": translation, "direction": direction})
        check = {"wordset_id": WID, "text": "Lumen", "translation": "", "direction": "en2he"}
        self.tool("check", check, stored={"job_id": "J1", "pairs": [["Lumen", "\u05b0"]]})
        self.tool("check", {"wordset_id": WID, "text": "Lumen"})
        self.tool("check", dict(check, translation="Zorvak"), lists=en_list)
        self.tool("check", dict(check, translation="x" * 2001))
        repairs = [("en2he", "Lumen", "", [["Lumen", HT1]]),
                   ("he2en", HT1, "", [["Lumen", HT1]]),
                   ("en2he", "Lumen Zorvak", "", [["Lumen", HT1], ["Zorvak", HT2]]),
                   ("en2he", "Lumen", "", [["Lumen", HT1], ["Absentix", HX]])]
        for direction, text, translation, pairs in repairs:
            stored = {"job_id": "J1", "pairs": pairs}
            prep = {"wordset_id": WID, "text": text, "direction": direction}
            check_body = dict(prep, translation=translation)
            args = {"stored": stored, "lists": [], "prepare_body": body_text(prep),
                    "check_body": body_text(check_body)}
            def repair(args=args, direction=direction):
                prepared = self.outcome("prepare", args["prepare_body"], args["stored"], args["lists"])
                first = self.outcome("check", args["check_body"], args["stored"], args["lists"])
                body = json.loads(args["check_body"])
                target_side = 1 if direction == "en2he" else 0
                translated = body["translation"] + "".join(" " + args["stored"]["pairs"][i][target_side] for i in first["ok"]["applicable_missing"])
                body["translation"] = translated
                second = self.outcome("check", body_text(body), args["stored"], args["lists"])
                return {"prepare": prepared["ok"], "check_1": first["ok"], "translation_2": translated, "check_2": second["ok"]}
            self.add("tool_repair", args, repair)

    def catalogue(self):
        self.records = []
        self.with_lists([])
        for name in ["nfc", "nfkd", "lower", "word", "space", "scan_he", "unpoint", "hebrew_letter", "nfc_acute", "nfc_hebrew"]:
            self.add("sweep_text", {"fn": name, "chunk": 4096}, lambda name=name: {"ok": self.sweep(name)})
        self.add("sweep_control", {"fn": "control", "chunk": 4096}, lambda: {"ok": self.sweep("control")})
        self.sequences_and_strip()
        self.lock_cases()
        self.wordset_cases()
        self.scan_cases()
        self.make_cases()
        self.work_cases()
        self.check_records(self.records, api=True)
        return self.records

    def check_records(self, records, api=False):
        assert len({(r["kind"], r["id"]) for r in records}) == len(records)
        if api:
            assert len({r["id"] for r in records}) == len(records)
        for record in records:
            self.kind, self.case = record["kind"], record["id"]
            assert all(unicodedata.category(c) != "Cs" for s in strings(record) for c in s)
            data = encoded(record)
            assert data.isascii() and len(data) <= 1048576
            if record["kind"] == "py_json":
                no_float(record["args"]["value"])
            if "stored" in record["args"]:
                job = record["args"]["stored"]["job_id"]
                assert job == unicodedata.normalize("NFC", job.strip())
        if api:
            for kind, floor in FLOORS.items():
                self.kind, self.case = kind, "floor"
                assert sum(r["kind"] == kind for r in records) >= floor

    def write(self, records):
        root = Path(self.args.out)
        counts = {kind: 0 for kind in FLOORS}
        counts["adapter"] = 0
        for record in records:
            self.kind, self.case = record["kind"], record["id"]
            directory = root / record["kind"]
            directory.mkdir(parents=True, exist_ok=True)
            (directory / (record["id"] + ".json")).write_bytes(encoded(record))
            counts[record["kind"]] += 1
        manifest = {"schema": "mordecai-vectors/1", "python": "3.12.13", "unidata": "15.0.0",
                    "source_commit": self.args.source_commit, "generator_sha256": self.generator_sha,
                    "images": {"api": self.args.api_image, "adapter": self.args.adapter_image}, "counts": counts}
        self.kind, self.case = "manifest", "MANIFEST"
        data = encoded(manifest)
        assert data.isascii() and len(data) <= 1048576
        (root / "MANIFEST.json").write_bytes(data)

    def adapter_records(self):
        root = Path(self.args.out)
        records = []
        tools = {"tool_make": "make-wordset", "tool_prepare": "translate", "tool_check": "check-translation"}
        for kind in ["tool_make", "tool_prepare", "tool_check", "tool_repair"]:
            for path in sorted((root / kind).glob("*.json")):
                self.kind, self.case = "adapter", path.stem
                source = json.loads(path.read_bytes())
                self.kind, self.case = "adapter", source["id"]
                assert source["source_commit"] == self.args.source_commit and source["generator_sha256"] == self.generator_sha
                if kind == "tool_repair":
                    calls = [("translate", source["args"]["prepare_body"]), ("check-translation", source["args"]["check_body"])]
                else:
                    calls = [(tools[kind], source["args"]["body"])]
                accept = True
                for name, body in calls:
                    try:
                        self.server.ARGUMENTS[name].model_validate(json.loads(body))
                    except (self.validation_error, json.JSONDecodeError):
                        accept = False
                records.append(self.header("adapter", source["id"], source["args"], {"accept": accept}))
        self.check_records(records)
        manifest = json.loads((root / "MANIFEST.json").read_bytes())
        assert len(records) == sum(manifest["counts"][kind] for kind in ["tool_make", "tool_prepare", "tool_check", "tool_repair"])
        assert records
        return records


def main(argv):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--phase", choices=["api", "adapter", "dump"], required=True)
    for flag in ["ref", "out", "source-commit", "api-image", "adapter-image"]:
        parser.add_argument("--" + flag, required=True)
    parser.add_argument("--fn")
    parser.add_argument("--from", dest="start", type=lambda s: int(s, 16))
    parser.add_argument("--to", dest="stop", type=lambda s: int(s, 16))
    args = parser.parse_args(argv)
    if platform.python_version() != "3.12.13" or unicodedata.unidata_version != "15.0.0" or re.fullmatch(r"[0-9a-fA-F]{40}", args.source_commit) is None:
        print("SETUP Python 3.12.13, Unicode 15.0.0 and a 40-hex source commit required", file=sys.stderr)
        return 2
    if args.phase == "dump" and (args.fn is None or args.start is None or args.stop is None or not 0 <= args.start <= args.stop <= 0x10ffff):
        parser.error("dump requires --fn NAME --from HEX --to HEX in Unicode range")
    generator = None
    try:
        generator = Generator(args)
        if args.phase == "dump":
            generator.kind, generator.case = "dump", args.fn
            fn = generator.sweep_function(args.fn)
            for cp in range(args.start, args.stop + 1):
                if 0xD800 <= cp <= 0xDFFF:
                    continue
                generator.case = f"U+{cp:04X}"
                print(f"{cp:04X}\t" + json.dumps(fn(chr(cp)), ensure_ascii=True))
        elif args.phase == "api":
            first = copy.deepcopy(generator.catalogue())
            second = generator.catalogue()
            assert [encoded(r) for r in first] == [encoded(r) for r in second]
            generator.write(first)
        else:
            first = generator.adapter_records()
            assert [encoded(r) for r in first] == [encoded(r) for r in generator.adapter_records()]
            existing = [json.loads(path.read_bytes()) for path in sorted(Path(args.out).glob("*/*.json")) if path.parent.name != "adapter"]
            generator.write(existing + first)
        return 0
    except Exception as exc:
        kind, case = (generator.kind, generator.case) if generator is not None else ("setup", "import")
        print(f"UNEXPECTED {kind}/{case} {type(exc).__name__}", file=sys.stderr)
        return 3


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
