import json
import re
import unicodedata
from pathlib import Path

import pytest
from mordecai import frames
from mordecai.frames import FrameError, FrameStore, canonicalize

GOLD = json.loads((Path(__file__).parent / "goldens" / "homograph_he.json").read_text(encoding="utf-8"))


def fr(lemma="cat", **over):
    base = {"kind": "entity", "head": {"lemma": lemma, "pos": "noun"}}
    base.update(over)
    return base


def key(frame):
    return canonicalize(frame).key


def test_key_stable_under_attr_and_part_order():
    a = fr(attrs={"demo_set": "x", "register": "y"})
    b = fr(attrs={"register": "y", "demo_set": "x"})
    assert key(a) == key(b)
    c1, c2 = fr("one"), fr("two")
    p1 = fr("pair", parts=[{"rel": "has_part", "frame": c1}, {"rel": "has_part", "frame": c2}])
    p2 = fr("pair", parts=[{"rel": "has_part", "frame": c2}, {"rel": "has_part", "frame": c1}])
    assert key(p1) == key(p2)


def test_surfaces_and_feats_not_in_identity():
    base = key(fr())
    assert key(fr(surface={"en": "cat"}, feats={"rank": 3}, status="reviewed")) == base


def test_slots_identity():
    base = key(fr())
    optional = fr(slots=[{"role": "agent", "type": "x", "required": False}])
    required = fr(slots=[{"role": "agent", "type": "x", "required": True}])
    assert key(optional) == base
    assert key(required) != base


def test_attr_classes():
    base = key(fr())
    assert key(fr(attrs={"register": "formal"})) == base
    assert key(fr(attrs={"demo_set": "demo"})) != base


@pytest.mark.parametrize("bad", [
    {"kind": "nope", "head": {"lemma": "x"}},
    {"kind": "entity", "head": {"lemma": "x"}, "parts": [{"rel": "nope", "child": "k"}]},
    {"kind": "entity", "head": {"lemma": "x"}, "attrs": {"nope": "1"}},
    {"kind": "entity", "head": {"lemma": "x"}, "slots": [{"role": "nope"}]},
    {"kind": "entity", "head": {"lemma": "x"}, "parts": [{"rel": "has_part", "card": "nope", "child": "k"}]},
    {"kind": "entity", "head": {}},
    {"kind": "entity"},
])
def test_vocabulary_rejects(bad):
    with pytest.raises(FrameError):
        canonicalize(bad)


def test_put_children_by_reference_and_merge(tmp_path):
    st = FrameStore(tmp_path)
    child = fr("wheel")
    k = st.put(fr("car", parts=[{"rel": "has_part", "frame": child}]))
    doc = st.get(k)
    assert doc["parts"][0]["child"] == key(child)
    assert st.get(key(child)) is not None
    st.put(fr("cat", surface={"en": {"text": "cat", "status": "auto"}}))
    st.put(fr("cat", surface={"en": {"text": "cat", "status": "verified"}}))
    assert st.get(key(fr("cat")))["surface"]["en"]["status"] == "verified"


def test_replaced_surface_leaves_the_index(tmp_path):
    st = FrameStore(tmp_path)
    k = st.put(fr("thing", surface={"en": {"text": "oldform", "alt": ["oldalt"], "status": "auto"},
                                    "he": {"text": "שלום", "status": "auto"}}))
    other = st.put(fr("other", surface={"en": {"text": "oldform", "status": "auto"}}))
    assert st.lookup_by_surface("en", "oldform") == sorted([k, other])
    assert st.lookup_by_surface("en", "oldalt") == [k]
    new = {"en": {"text": "newform", "alt": ["newalt"], "status": "verified"}}
    assert st.put(fr("thing", surface=new)) == k
    for s in (st, FrameStore(tmp_path), FrameStore(tmp_path, readonly=True)):
        assert s.lookup_by_surface("en", "oldform") == [other]
        assert s.lookup_by_surface("en", "oldalt") == []
        assert s.lookup_by_surface("en", "newform") == [k]
        assert s.lookup_by_surface("en", "newalt") == [k]
        assert s.lookup_by_surface("he", "שלום") == [k]
    assert st.stats() == FrameStore(tmp_path).stats()
    st.build_index()
    assert st.lookup_by_surface("en", "oldform") == [other]


def test_kept_surface_stays_in_the_index(tmp_path):
    st = FrameStore(tmp_path)
    k = st.put(fr("thing", surface={"en": {"text": "kept", "alt": ["keptalt"], "status": "verified"}}))
    st.put(fr("thing", surface={"en": {"text": "refused", "status": "auto"}}))
    for s in (st, FrameStore(tmp_path)):
        assert s.lookup_by_surface("en", "kept") == s.lookup_by_surface("en", "keptalt") == [k]
        assert s.lookup_by_surface("en", "refused") == []


@pytest.mark.parametrize("first,second,want", [
    ("auto", "reviewed", "reviewed"), ("auto", "locked", "locked"), ("reviewed", "locked", "locked"),
    ("reviewed", "auto", "reviewed"), ("locked", "reviewed", "locked"), ("locked", "auto", "locked"),
])
def test_frame_status_rank(tmp_path, monkeypatch, first, second, want):
    v = dict(frames.vocab(), frame_status=["auto", "reviewed", "locked"])
    monkeypatch.setattr(frames, "_vocab", v)
    st = FrameStore(tmp_path)
    k = st.put(fr(status=first))
    st.put(fr(status=second))
    assert st.get(k)["status"] == want
    assert FrameStore(tmp_path).get(k)["status"] == want


SURFACE_RANK = {"source": 0, "auto": 0, "verified": 1, "locked": 2}


@pytest.mark.parametrize("first", SURFACE_RANK)
@pytest.mark.parametrize("second", SURFACE_RANK)
def test_surface_status_rank(tmp_path, first, second):
    st = FrameStore(tmp_path)
    k = st.put(fr(surface={"en": {"text": "aaa", "status": first}}))
    st.put(fr(surface={"en": {"text": "bbb", "status": second}}))
    want = "bbb" if SURFACE_RANK[second] > SURFACE_RANK[first] else "aaa"
    assert st.get(k)["surface"]["en"]["text"] == want


def test_bare_derivation():
    def bare(lang, txt):
        return canonicalize(fr(surface={lang: txt})).doc["surface"][lang]["bare"]

    assert bare("he", "שַׂעֲרָה") == "שערה"
    assert bare("ar", "الْمَاءُ") == "الماء"
    assert bare("en", "Water") == "water"


def test_alt_spellings_and_rebuild(demo, tmp_path):
    be = [frames.canonicalize(f).key for f in frames.demo_frames() if f["head"]["lemma"] == "be"][0]
    hits = demo.lookup_by_surface("he", "היתה")
    assert hits == [be]
    again = FrameStore(demo.root)
    assert again.count() == demo.count() == 21
    assert again.lookup_by_surface("he", "היתה") == hits


def test_storm_is_not_a_reading_of_the_hair_spelling(demo):
    lemma = {frames.canonicalize(f).key: f["head"]["lemma"] for f in frames.demo_frames()}
    assert [lemma[k] for k in demo.lookup_by_surface("he", "שערה")] == ["hair"]
    assert [lemma[k] for k in demo.lookup_by_surface("he", "סערה")] == ["storm"]


def test_inbox_rejects_bad_doc(tmp_path):
    st = FrameStore(tmp_path)
    (st.inbox / "bad.json").write_text('{"kind": "nope"}', encoding="utf-8")
    (st.inbox / "good.json").write_text(json.dumps(fr("ok")), encoding="utf-8")
    assert st.ingest_inbox() == {"ingested": 1, "rejected": 1}
    assert (st.rejected / "bad.json").exists() and (st.rejected / "bad.err").exists()


def test_readonly_store(tmp_path):
    missing = tmp_path / "nothing"
    st = FrameStore(missing, readonly=True)
    assert not missing.exists() and st.count() == 0
    with pytest.raises(FrameError, match="read-only"):
        st.put(fr())
    with pytest.raises(FrameError, match="read-only"):
        st.ingest_inbox()
    assert not missing.exists()


def test_demo_frames_carry_demo_set():
    for f in frames.demo_frames():
        assert f["attrs"]["demo_set"] == "demo"


def test_demo_golden_readings_match():
    def nfc(s):
        return unicodedata.normalize("NFC", s)

    gold = {(h["bare"], h.get("occ", 1)): nfc(h["reading"]) for h in GOLD["items"][0]["homographs"]}
    by_lemma = {f["head"]["lemma"]: nfc(f["surface"]["he"]["text"]) for f in frames.demo_frames()}
    assert by_lemma["sarah"] == gold[("שרה", 1)]
    assert by_lemma["sing"] == gold[("שרה", 2)]
    reviewed = {h["bare"]: nfc(h["reading"]) for h in GOLD["items"][1]["homographs"]}
    assert by_lemma["hair"] == reviewed["שערה"] and by_lemma["storm"] == reviewed["סערה"]


def test_the_reviewed_seed_is_marked_verified():
    seed = GOLD["items"][0]
    readings = {unicodedata.normalize("NFC", h["reading"]) for h in seed["homographs"]}
    marked = [f["surface"]["he"] for f in frames.demo_frames()
              if unicodedata.normalize("NFC", f["surface"]["he"]["text"]) in readings]
    assert len(marked) == 2
    assert all(s["status"] == "verified" and s.get("verified_by") == "golden" for s in marked)
    assert "reviewed by a native speaker" in seed["note"] and "not reviewed" not in seed["note"]
    assert "Gold readings come from a native-speaker reviewer" in GOLD["_note"]
    assert "not reviewed" not in GOLD["_note"]
    gold = {unicodedata.normalize("NFC", h["reading"]) for item in GOLD["items"] for h in item["homographs"]}
    for f in frames.demo_frames():
        he = f["surface"]["he"]
        if unicodedata.normalize("NFC", he["text"]) not in gold:
            assert he["status"] == "auto" and "verified_by" not in he, f["head"]["lemma"]


def test_demo_keys():
    keys = frames.demo_keys()
    assert len(keys) == 21 and keys == frames.demo_keys()
    assert all(re.fullmatch(r"[0-9a-f]{64}", k) for k in keys)


def test_store_singleton(fresh_store, monkeypatch, tmp_path):
    assert frames.store() is frames.store()
    frames._default_store = None
    monkeypatch.setenv("FRAMES_DIR", str(tmp_path / "absent"))
    st = frames.store()
    assert st.readonly and st.count() == 0
