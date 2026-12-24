#!/usr/bin/env python3
"""Idempotent merge of the Draqen permission-atom and event catalogues.

Inputs  (relative to catalogs/): permissions.md, events.md (base),
        addenda/*-permissions.md, addenda/*-events.md.
Outputs (written into catalogs/): permissions.merged.yaml, events.merged.yaml,
        permissions.merged.md, events.merged.md, MERGE-REPORT.md.

Usage:  python3 catalogs/tools/merge.py [--check] [--scan DIR ...]
  --check  exit 1 when open conflicts, validation errors or unregistered names remain
  --scan   extra directories (relative to docs/) to scan for cited names, default data-model

Stdlib only. Output is deterministic (no timestamps). See catalogs/README.md.
"""
import json
import os
import re
import sys
from collections import OrderedDict, defaultdict

HERE = os.path.dirname(os.path.abspath(__file__))
CAT = os.path.dirname(HERE)
DOCS = os.path.dirname(CAT)
ADD = os.path.join(CAT, "addenda")

ROLES = ["OW", "AD", "DV", "DL", "QA", "PM", "SA", "SL", "VW", "CA", "CU", "GU"]
ROLE_MT = {"OW": "internal", "AD": "internal", "DV": "internal", "DL": "internal", "QA": "internal",
           "PM": "internal", "SA": "internal", "SL": "internal", "VW": "internal",
           "CA": "customer", "CU": "customer", "GU": "guest"}
MACROS = {"*I": ROLES[:9], "*W": ROLES[:8], "*A": ROLES}
SCOPE_L = {"W": "workspace", "T": "team", "P": "project", "I": "issue_type", "C": "customer",
           "L": "label", "N": "instance"}
SCOPES_OK = set(SCOPE_L.values()) | {"transition", "field", "share", "user", "none"}
COND_L = {"o": "own_only", "c": "same_customer", "k": "status_category_in"}
COND_ORDER = "ock"
MT_L = {"I": "internal", "C": "customer", "G": "guest"}
AUDIT_OK = {"none", "log", "security"}
ATOM_FIELDS = ["description", "scopes", "conds", "member_types", "plan", "audit", "guards"]
HARD_FIELDS = ["scopes", "conds", "member_types", "plan", "audit"]
FLAG_KEYS = ["dynamic", "baseline", "instance", "phase", "setting_gate"]
EVENT_FIELDS = ["trigger", "payload", "visibility", "webhook", "notify_rule", "consumers_other",
                "idempotency", "ordering", "store"]

ATOM_RE = re.compile(r"^[a-z][a-z0-9_]*(\.[a-z0-9_<>*-]+)+$")
ATOM_STATIC_RE = re.compile(r"^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$")
EVENT_RE = re.compile(r"^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$")
EVENT_NAME_CHARS = re.compile(r"^[a-z][a-z0-9_]*\.[a-z][a-z0-9_|/.]*$")
KEY_RE = re.compile(r"^[a-z][a-z0-9_.]*$")

STORE_TEXT = {
    "IE": "issue_events, life of the issue (monthly partitions, optional cold archive after 24 months)",
    "AL": "audit_log, plan retention",
    "OB": "outbox 7 days after relay plus change_log 30 days, no durable history",
}


# ----------------------------------------------------------------------------
# generic helpers
# ----------------------------------------------------------------------------
def read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def norm(s):
    s = (s or "").replace("`", "").replace("\\|", "|")
    return re.sub(r"\s+", " ", s).strip()


def rel(path):
    return os.path.relpath(path, CAT)


def split_row(line):
    """Split a markdown table row on pipes outside backticks."""
    line = line.strip()
    if line.startswith("|"):
        line = line[1:]
    if line.endswith("|") and not line.endswith("\\|"):
        line = line[:-1]
    cells, cur, in_code, i = [], [], False, 0
    while i < len(line):
        c = line[i]
        if c == "\\" and i + 1 < len(line) and line[i + 1] == "|":
            cur.append("\\|")
            i += 2
            continue
        if c == "`":
            in_code = not in_code
        if c == "|" and not in_code:
            cells.append("".join(cur).strip())
            cur = []
        else:
            cur.append(c)
        i += 1
    cells.append("".join(cur).strip())
    return cells


def is_sep(line):
    return bool(re.match(r"^\|?\s*:?-{2,}", line.strip())) and set(line.strip()) <= set("|-: ")


class Table:
    def __init__(self, file, heading, header, rows, line):
        self.file, self.heading, self.header, self.rows, self.line = file, heading, header, rows, line


def parse_md(path):
    """Return (tables, yaml_blocks). Fenced blocks are skipped for tables."""
    text = read(path)
    lines = text.split("\n")
    tables, blocks = [], []
    heading, i, n = "", 0, len(lines)
    while i < n:
        ln = lines[i]
        if ln.startswith("```"):
            lang = ln[3:].strip()
            j = i + 1
            while j < n and not lines[j].startswith("```"):
                j += 1
            if lang in ("yaml", "yml"):
                blocks.append((i + 2, lines[i + 1:j], heading))
            i = j + 1
            continue
        m = re.match(r"^(#{1,6})\s+(.*)", ln)
        if m:
            heading = m.group(2).strip()
        if ln.lstrip().startswith("|") and i + 1 < n and is_sep(lines[i + 1]):
            header = [norm(c) for c in split_row(ln)]
            rows, j = [], i + 2
            while j < n and lines[j].lstrip().startswith("|"):
                rows.append((j + 1, split_row(lines[j])))
                j += 1
            tables.append(Table(path, heading, header, rows, i + 1))
            i = j
            continue
        i += 1
    return tables, blocks


def parse_flow_value(s, i):
    while i < len(s) and s[i] in " \t":
        i += 1
    if i >= len(s):
        return "", i
    c = s[i]
    if c == '"' or c == "'":
        j, out = i + 1, []
        while j < len(s) and s[j] != c:
            if s[j] == "\\" and j + 1 < len(s):
                j += 1
            out.append(s[j])
            j += 1
        return "".join(out), j + 1
    if c == "[":
        items, i = [], i + 1
        while i < len(s):
            while i < len(s) and s[i] in " \t,":
                i += 1
            if i < len(s) and s[i] == "]":
                i += 1
                break
            v, i = parse_flow_value(s, i)
            items.append(v)
        return items, i
    if c == "{":
        return parse_flow_map(s, i)
    j = i
    while j < len(s) and s[j] not in ",}]":
        j += 1
    tok = s[i:j].strip()
    if tok in ("true", "false"):
        return tok == "true", j
    return tok, j


def parse_flow_map(s, i=0):
    while i < len(s) and s[i] != "{":
        i += 1
    i += 1
    out = OrderedDict()
    while i < len(s):
        while i < len(s) and s[i] in " \t,":
            i += 1
        if i >= len(s) or s[i] == "}":
            i += 1
            break
        j = i
        if s[i] in "\"'":
            k, i = parse_flow_value(s, i)
        else:
            while j < len(s) and s[j] != ":":
                j += 1
            k, i = s[i:j].strip(), j
        while i < len(s) and s[i] in " :\t":
            i += 1
        v, i = parse_flow_value(s, i)
        out[k] = v
    return out, i


# ----------------------------------------------------------------------------
# grants
# ----------------------------------------------------------------------------
def canon_conds(letters):
    return "".join(c for c in COND_ORDER if c in letters)


def cell_grant(cell):
    c = norm(cell)
    if c in ("", "·", "-", "—", "–"):
        return "-"
    tok = c.split()[0].rstrip("*")
    if tok.upper() == "N/A":
        return "-"
    if tok == "A" or tok == "O" or tok == "D":
        return tok
    m = re.match(r"^C:([ock]+)", tok)
    if m:
        return "C:" + canon_conds(m.group(1))
    return "?" + tok


def seed_grants(val):
    toks = val if isinstance(val, list) else str(val).replace(",", " ").split()
    g = {r: "-" for r in ROLES}
    bad = []
    for tok in toks:
        tok = tok.strip()
        if not tok or tok == "-":
            continue
        m = re.match(r"^(\*[IWA]|[A-Z]{2})(?:~([ock]+)|=([OD]))?$", tok)
        if not m or (m.group(1) not in MACROS and m.group(1) not in ROLES):
            bad.append(tok)
            continue
        who = MACROS.get(m.group(1), [m.group(1)])
        if m.group(2):
            code = "C:" + canon_conds(m.group(2))
        elif m.group(3):
            code = m.group(3)
        else:
            code = "A"
        for r in who:
            g[r] = code
    return g, bad


def grants_str(g):
    return " ".join("%s=%s" % (r, g.get(r, "-")) for r in ROLES)


# ----------------------------------------------------------------------------
# catalogue source model
# ----------------------------------------------------------------------------
class Src:
    """One input file."""

    def __init__(self, path, kind):
        self.path, self.kind = path, kind
        self.name = rel(path)
        base = os.path.basename(path)
        self.is_base = os.path.dirname(path) == CAT
        self.is_fix = base.startswith("00-merge-fixes")
        self.order = (0, "") if self.is_base else ((2, base) if self.is_fix else (1, base))


def list_sources(suffix):
    out = []
    base = os.path.join(CAT, suffix + ".md")
    if os.path.exists(base):
        out.append(Src(base, suffix))
    if os.path.isdir(ADD):
        for f in sorted(os.listdir(ADD)):
            if f.endswith("-" + suffix + ".md"):
                out.append(Src(os.path.join(ADD, f), suffix))
    out.sort(key=lambda s: s.order)
    return out


def entity_ids(cell):
    """Backticked identifiers of a cell, with a|b / a/b shorthand expanded."""
    ids = []
    for tok in re.findall(r"`([^`]+)`", cell):
        tok = tok.strip()
        ids.extend(expand_name(tok))
    return ids


def expand_name(tok):
    if "|" in tok or "/" in tok:
        m = re.match(r"^([a-z][a-z0-9_]*)\.([a-z0-9_]+(?:[|/][a-z0-9_]+)+)$", tok)
        if m:
            return ["%s.%s" % (m.group(1), v) for v in re.split(r"[|/]", m.group(2))]
    return [tok]


def pre_comma_ids(cell):
    return entity_ids(cell)


class Atoms:
    def __init__(self):
        self.defs = defaultdict(list)      # id -> [dict(src, kind, line, attrs...)]
        self.grants = defaultdict(list)    # id -> [(src, kind, grants dict, raw cells)]
        self.requires = defaultdict(list)  # id -> [(src, [ids])]
        self.groups = {}                   # (src.name, id) -> group string
        self.keys = OrderedDict()          # entitlement key -> list of (src, minplan, kind)
        self.dyn_families = []
        self.refs_unparsed = []            # (src, line, text)
        self.overrides = []
        self.catalog_meta = {}
        self.seed_bad = []
        self.notes_other_requires = []

    # ---- ingest -----------------------------------------------------------
    def ingest(self, src):
        tables, blocks = parse_md(src.path)
        for t in tables:
            h = t.header
            h0 = h[0].lower() if h else ""
            hl = [x.lower() for x in h]
            if h0 == "atom" and len(h) >= 6 and "scopes" in hl:
                self._rows(src, t)
            elif h0 == "atom" and len(h) >= 12 and h[1:13] == ROLES:
                self._matrix(src, t)
            elif h0 == "atom" and len(h) == 2 and hl[1] in ("requires", "needs"):
                for ln, cells in t.rows:
                    aid = norm(cells[0])
                    self.requires[aid].append((src, entity_ids(cells[1])))
            elif h0 == "key" and len(h) >= 2 and hl[1] in ("min plan", "kind"):
                self._keys(src, t)
        for line0, blines, heading in blocks:
            self._seed(src, line0, blines)

    def _rows(self, src, t):
        hl = [x.lower() for x in t.header]
        col = {}
        for i, h in enumerate(hl):
            if h == "atom":
                col["id"] = i
            elif h.startswith("description"):
                col["description"] = i
            elif h.startswith("scopes"):
                col["scopes"] = i
            elif h.startswith("conds"):
                col["conds"] = i
            elif h.startswith("member"):
                col["member_types"] = i
            elif h.startswith("plan"):
                col["plan"] = i
            elif h.startswith("audit"):
                col["audit"] = i
            elif h.startswith("guards"):
                col["guards"] = i
        for ln, cells in t.rows:
            if len(cells) < len(t.header):
                cells = cells + [""] * (len(t.header) - len(cells))
            ids = entity_ids(cells[col["id"]])
            if not ids:
                self.refs_unparsed.append((src, ln, "atom row without backticked id: " + cells[0][:60]))
                continue
            for aid in ids:
                d = {"src": src, "kind": "row", "line": ln, "id": aid, "heading": t.heading}
                d["description"] = norm(cells[col["description"]]) if "description" in col else None
                d["scopes"] = canon_list(cells[col["scopes"]]) if "scopes" in col else None
                d["conds"] = canon_conds_words(cells[col["conds"]]) if "conds" in col else None
                d["member_types"] = canon_mt(cells[col["member_types"]]) if "member_types" in col else None
                d["plan"] = norm(cells[col["plan"]]) if "plan" in col else None
                d["audit"] = norm(cells[col["audit"]]) if "audit" in col else None
                d["guards"] = norm(cells[col["guards"]]) if "guards" in col else None
                d["raw_description"] = cells[col["description"]].strip() if "description" in col else None
                d["raw_guards"] = cells[col["guards"]].strip() if "guards" in col else None
                self.defs[aid].append(d)
                m = re.search(r"\(`([a-z_]+)`", t.heading)
                self.groups[(src.name, aid)] = m.group(1) if m else None

    def _matrix(self, src, t):
        for ln, cells in t.rows:
            if len(cells) < 13:
                continue
            ids = entity_ids(cells[0])
            if not ids:
                continue
            g = {r: cell_grant(cells[1 + i]) for i, r in enumerate(ROLES)}
            for aid in ids:
                self.grants[aid].append((src, "matrix", ln, g))

    def _keys(self, src, t):
        hl = [x.lower() for x in t.header]
        for ln, cells in t.rows:
            ids = entity_ids(cells[0])
            if not ids:
                continue
            kind = norm(cells[hl.index("kind")]) if "kind" in hl and hl.index("kind") < len(cells) else "feature"
            minp = norm(cells[hl.index("min plan")]) if "min plan" in hl and hl.index("min plan") < len(cells) else ""
            note = norm(cells[-1]) if len(cells) > 2 else ""
            for k in ids:
                self.keys.setdefault(k, []).append((src, minp, kind, note))

    def _seed(self, src, line0, blines):
        group = None
        for off, raw in enumerate(blines):
            s = raw.strip()
            ln = line0 + off
            m = re.match(r"^group:\s*(\S+)", s)
            if m:
                group = m.group(1).strip("\"'")
                continue
            if s.startswith("- {") or s.startswith("-{"):
                try:
                    d, _ = parse_flow_map(s[1:].strip())
                except Exception as e:  # pragma: no cover
                    self.seed_bad.append((src, ln, "unparseable seed row: %s" % e))
                    continue
                self._seed_atom(src, ln, group, d)
                continue
            if s.startswith("- id:"):
                self.seed_bad.append((src, ln, "block-style seed rows are not supported, use flow style"))
                continue
            m = re.match(r"^\"?([a-z][a-z0-9_.<>*-]*)\"?\s*:\s*(.*)$", s)
            if m and m.group(1) not in ("group", "ui_row", "atoms", "requires", "implies",
                                         "catalog_version", "role_codes", "role_member_type",
                                         "role_default_scope", "dynamic_families"):
                v = m.group(2).strip()
                if v.startswith("["):
                    lst, _ = parse_flow_value(v, 0)
                    self.requires[m.group(1)].append((src, [x for x in lst if x]))
                elif re.match(r"^\"?[a-z][a-z0-9_.]*\.[a-z0-9_.]+\"?$", v):
                    self.requires[m.group(1)].append((src, [v.strip('"')]))

    def _seed_atom(self, src, ln, group, d):
        if "role" in d and "atom" in d:
            return
        if "regex" in d and "referent" in d:
            self.dyn_families.append((src, d))
            return
        aid = d.get("id")
        if not aid:
            self.seed_bad.append((src, ln, "seed row without id"))
            return
        sc = d.get("scopes", "")
        scopes = [SCOPE_L.get(c, c) for c in sc] if isinstance(sc, str) and re.match(r"^[WTPICLN]+$", sc) \
            else (sc if isinstance(sc, list) else [x for x in re.split(r"[,\s]+", str(sc)) if x])
        cd = d.get("conds", d.get("conditions", "-"))
        if isinstance(cd, list):
            conds = sorted(norm(x) for x in cd if norm(x) not in ("-", ""))
        elif re.match(r"^[ock]+$", str(cd)):
            conds = [COND_L[c] for c in COND_ORDER if c in cd]
        else:
            conds = canon_conds_words(str(cd))
        gate = [c for c in conds if c.startswith("setting:")]
        conds = [c for c in conds if not c.startswith("setting:")]
        mt = d.get("mt", d.get("member_types", ""))
        if isinstance(mt, list):
            mts = sorted(norm(x) for x in mt)
        elif re.match(r"^[ICG]+$", str(mt)):
            mts = sorted(MT_L[c] for c in str(mt))
        else:
            mts = canon_mt(str(mt))
        g, bad = seed_grants(d.get("grants", [])) if "grants" in d else (None, [])
        rec = {"src": src, "kind": "seed", "line": ln, "id": aid, "group": group,
               "scopes": sorted(scopes), "conds": conds, "member_types": mts,
               "plan": d.get("plan"), "audit": d.get("audit"),
               "flags": {k: d[k] for k in FLAG_KEYS if k in d}}
        if gate:
            rec["flags"]["setting_gate"] = gate[0][len("setting:"):]
        self.defs[aid].append(rec)
        if g is not None:
            self.grants[aid].append((src, "seed", ln, g))
        for b in bad:
            self.seed_bad.append((src, ln, "%s: unknown grant token %r" % (aid, b)))
        if group:
            self.groups.setdefault((src.name, aid), None)
            if self.groups[(src.name, aid)] is None:
                self.groups[(src.name, aid)] = group


def canon_list(cell):
    c = norm(cell)
    if c in ("", "-", "—"):
        return []
    return sorted(x.strip() for x in re.split(r"[,\s]+", c) if x.strip())


def canon_conds_words(cell):
    c = norm(cell)
    if c in ("", "-", "—"):
        return []
    return sorted(x.strip() for x in re.split(r"[,\s]+", c) if x.strip())


def canon_mt(cell):
    c = norm(cell).lower()
    if c in ("", "-"):
        return []
    return sorted(x.strip() for x in re.split(r"[/,\s]+", c) if x.strip())


# ----------------------------------------------------------------------------
# atom merge
# ----------------------------------------------------------------------------
def merge_atoms(A, srcs):
    """Returns (merged atoms dict, conflicts list, resolved list, errors list, missing_grants list)."""
    conflicts, resolved, errors = [], [], []
    merged = OrderedDict()
    fixsrc = {s.name for s in srcs if s.is_fix}
    order = {s.name: i for i, s in enumerate(srcs)}
    all_ids = sorted(set(A.defs) | set(A.grants), key=lambda x: (min(order[d["src"].name] for d in (A.defs.get(x, []) + [{"src": s} for s, *_ in A.grants.get(x, [])])), x))
    first_order = {}
    for aid in all_ids:
        per_file = OrderedDict()  # src name -> dict(row=..., seed=..., matrix=...)
        for d in A.defs.get(aid, []):
            per_file.setdefault(d["src"].name, {})[d["kind"]] = d
        for src, kind, ln, g in A.grants.get(aid, []):
            per_file.setdefault(src.name, {}).setdefault("g_" + kind, (ln, g))
        rec = {"id": aid, "sources": [], "grants_sources": [], "unregistered": aid not in A.defs}
        # per-file effective attrs
        file_attrs = OrderedDict()
        for fname, parts in per_file.items():
            row, seed = parts.get("row"), parts.get("seed")
            eff = {}
            for fld in ATOM_FIELDS:
                for d in (row, seed):
                    if d and d.get(fld) is not None:
                        eff[fld] = d[fld]
                        break
            if row and seed:
                for fld in HARD_FIELDS:
                    if row.get(fld) is not None and seed.get(fld) is not None and row[fld] != seed[fld]:
                        item = {"id": aid, "kind": "atom", "field": fld,
                                "values": [(fname + " (table)", row[fld]), (fname + " (seed)", seed[fld])],
                                "files": [fname]}
                        (resolved if fname in fixsrc or False else conflicts).append(item)
                        eff[fld] = seed[fld]
            flags = (seed or {}).get("flags", {})
            gm, gs = parts.get("g_matrix"), parts.get("g_seed")
            if gm and gs and gm[1] != gs[1]:
                diff = [r for r in ROLES if gm[1][r] != gs[1][r]]
                conflicts.append({"id": aid, "kind": "atom", "field": "grants",
                                  "values": [(fname + " (matrix)", " ".join("%s=%s" % (r, gm[1][r]) for r in diff)),
                                             (fname + " (seed)", " ".join("%s=%s" % (r, gs[1][r]) for r in diff))],
                                  "files": [fname], "intra": True})
            g = gs[1] if gs else (gm[1] if gm else None)
            file_attrs[fname] = {"eff": eff, "grants": g, "flags": flags, "has_def": bool(row or seed)}
            rec["sources"].append(fname)
        # merge across files
        final, flags = {}, {}
        fixed_fields = set()
        for fname, fa in file_attrs.items():
            for fld, v in fa["eff"].items():
                if fname in fixsrc:
                    final[fld] = v
                    fixed_fields.add(fld)
                elif fld not in final:
                    final[fld] = v
            flags.update(fa["flags"])
            if fa["grants"] is not None:
                if fname in fixsrc:
                    rec["grants"] = fa["grants"]
                    rec["grants_from_fix"] = True
                elif "grants" not in rec:
                    rec["grants"] = fa["grants"]
                    rec["grants_src"] = fname
                if fname not in rec["grants_sources"]:
                    rec["grants_sources"].append(fname)
        # cross-file conflicts
        for fld in HARD_FIELDS + ["description", "guards", "grants"]:
            vals = OrderedDict()
            for fname, fa in file_attrs.items():
                if fname in fixsrc:
                    continue
                v = fa["grants"] if fld == "grants" else fa["eff"].get(fld)
                if v is None:
                    continue
                key = grants_str(v) if fld == "grants" else json.dumps(v)
                vals.setdefault(key, []).append((fname, v))
            if len(vals) > 1:
                fixed = (fld == "grants" and rec.get("grants_from_fix")) or (fld != "grants" and fld in fixed_fields)
                item = {"id": aid, "kind": "atom", "field": fld, "files": sorted({f for vs in vals.values() for f, _ in vs}),
                        "values": [(", ".join(f for f, _ in vs), (grants_str(vs[0][1]) if fld == "grants" else vs[0][1]))
                                   for vs in vals.values()]}
                (resolved if fixed else conflicts).append(item)
        if rec.get("grants_from_fix") and rec.get("grants_src"):
            first = next(fa["grants"] for fn, fa in file_attrs.items() if fn == rec["grants_src"])
            if grants_str(first) != grants_str(rec["grants"]):
                diff = [r for r in ROLES if first[r] != rec["grants"][r]]
                resolved.append({"id": aid, "kind": "atom", "field": "grants (override)", "files": [rec["grants_src"]],
                                 "values": [(rec["grants_src"], " ".join("%s=%s" % (r, first[r]) for r in diff)),
                                            ("fix", " ".join("%s=%s" % (r, rec["grants"][r]) for r in diff))]})
        # intra-file conflicts resolved by a fix on the same id
        for c in list(conflicts):
            if c["id"] == aid and c.get("intra") is not None or (c["id"] == aid and len(c["files"]) == 1):
                pass
        for fld in ATOM_FIELDS:
            rec[fld] = final.get(fld)
        rec["flags"] = flags
        merged[aid] = rec
    # move intra-file conflicts covered by fixes into resolved
    still = []
    for c in conflicts:
        rec = merged[c["id"]]
        if c["field"] == "grants" and rec.get("grants_from_fix"):
            resolved.append(c)
        elif c["field"] != "grants" and any(fn in fixsrc for fn in rec["sources"]) and c["field"] in _fix_fields(A, c["id"], fixsrc):
            resolved.append(c)
        else:
            still.append(c)
    conflicts = still
    return merged, conflicts, resolved


def _fix_fields(A, aid, fixsrc):
    out = set()
    for d in A.defs.get(aid, []):
        if d["src"].name in fixsrc:
            out |= {f for f in ATOM_FIELDS if d.get(f) is not None}
    return out


# ----------------------------------------------------------------------------
# events
# ----------------------------------------------------------------------------
HDR_MAP = [
    (re.compile(r"^event$"), "type"),
    (re.compile(r"^trigger"), "trigger"),
    (re.compile(r"^payload"), "payload"),
    (re.compile(r"^vis"), "visibility"),
    (re.compile(r"^(wh|webhook)"), "webhook"),
    (re.compile(r"^(nt|notify)"), "notify_rule"),
    (re.compile(r"^(other|consumers)"), "consumers_other"),
    (re.compile(r"^keys"), "keys"),
    (re.compile(r"^idempotency"), "keys"),
    (re.compile(r"^order"), "ordering"),
]
AMEND_HDR = re.compile(r"^(existing )?event")


class Events:
    def __init__(self):
        self.defs = defaultdict(list)
        self.amend = []   # dict(src, line, events, kind, text, heading)
        self.bad = []
        self.overrides = []   # (src, line, event, {field: value})
        self.sections = {}  # (src.name, id) -> section title

    def ingest(self, src):
        tables, _ = parse_md(src.path)
        for t in tables:
            h = [x.lower() for x in t.header]
            if not h or not AMEND_HDR.match(h[0]):
                continue
            if src.is_fix and len(h) >= 2 and h[1] == "emitter" and "trigger" not in " ".join(h):
                cols = {"emitter": "emitter", "visibility": "visibility", "ordering": "ordering",
                        "idempotency": "idempotency", "store": "store",
                        "other consumers": "consumers_other"}
                for ln, cells in t.rows:
                    ids = entity_ids(cells[0])
                    vals = {}
                    for i, name in enumerate(h[1:], 1):
                        if name in cols and i < len(cells) and norm(cells[i]):
                            vals[cols[name]] = norm(cells[i])
                    for e in ids:
                        self.overrides.append((src, ln, e, vals))
            elif "trigger" in " ".join(h) or ("trigger · emitter" in h):
                self._rows(src, t, h)
            elif len(h) >= 2 and re.match(r"^(field|extension|amendment|correction|change|use by|added value|catalogue)", h[1]):
                self._amend(src, t, h)

    def _rows(self, src, t, h):
        col = {}
        for i, name in enumerate(h):
            for rx, key in HDR_MAP:
                if rx.match(name) and key not in col:
                    col[key] = i
                    break
        for ln, cells in t.rows:
            cells = cells + [""] * (len(h) - len(cells))
            ids = entity_ids(cells[col["type"]])
            if not ids:
                self.bad.append((src, ln, "event row without backticked name: " + cells[0][:60]))
                continue
            hm = re.search(r"module `([a-z_]+)`", t.heading) or re.search(r"\(`([a-z_]+)`", t.heading)
            for eid in ids:
                d = {"src": src, "line": ln, "id": eid, "heading": t.heading,
                     "default_emitter": hm.group(1) if hm else None}
                for key in ("trigger", "payload", "visibility", "webhook", "notify_rule", "consumers_other", "ordering"):
                    d[key] = cells[col[key]].strip() if key in col else None
                d["keys"] = cells[col["keys"]].strip() if "keys" in col else None
                self.defs[eid].append(d)

    def _amend(self, src, t, h):
        enum = ("added value" in h) or ("extension" in h[1]) or ("enum" in t.heading.lower())
        for ln, cells in t.rows:
            evs = [e for e in entity_ids(cells[0]) if re.match(r"^[a-z][a-z0-9_]*\.[a-z0-9_*\[\].|/]+$", e)]
            text = " | ".join(norm(c) for c in cells[1:])
            raw = " | ".join(c.strip() for c in cells[1:])
            is_enum = enum or bool(re.search(r"\benum\b|added value|\bgains\b|\balso\b|\badds\b", text, re.I))
            self.amend.append({"src": src, "line": ln, "events": evs, "cell0": norm(cells[0]),
                               "kind": "enum_extension" if is_enum else (
                                   "erratum" if re.match(r"correction|change", h[1]) else "amendment"),
                               "text": raw, "heading": t.heading,
                               "values": re.findall(r"`([a-z][a-z0-9_.]*)`", raw)})


def parse_event(d):
    keys = d["keys"] or ""
    ik, ordering, store = None, d.get("ordering"), None
    m = re.match(r"^(.*?) · (\S+) · (.+)$", keys)
    if m:
        ik, ordering, store = m.group(1).strip(), m.group(2).strip(), m.group(3).strip()
    elif keys:
        ik = keys
    trig = d["trigger"] or ""
    emitter = None
    mm = re.search(r"emitter[ :]+`([a-z_]+)`", trig)
    m = re.search(r"[;·]\s*((?:`[a-z_]+`(?:\s*(?:,|/|and)\s*)?)+)\s*\.?\s*$", trig)
    if m:
        emitter = ", ".join(re.findall(r"`([a-z_]+)`", m.group(1)))
        trig = trig[:m.start()].strip()
    elif mm:
        emitter = mm.group(1)
    else:
        emitter = d["default_emitter"]
    payload, upd = d["payload"] or "", None
    m = re.match(r"^(.*?)\s·\s(.+)$", payload)
    if m:
        payload, upd = m.group(1).strip(), m.group(2).strip()
    dash = lambda x: "—" if (x or "").strip() in ("-", "—", "–") else (x or "").strip()
    return {"trigger": trig, "emitter": emitter, "payload": payload, "updated_from": upd,
            "visibility": (d["visibility"] or "").strip(), "webhook": dash(d["webhook"]),
            "notify_rule": dash(d["notify_rule"]), "consumers_other": dash(d["consumers_other"]),
            "idempotency": ik, "ordering": ordering, "store": store,
            "retention": retention_of(store)}


def retention_of(store):
    if not store:
        return None
    code = store.split()[0].strip("`")
    return STORE_TEXT.get(code, store)


def merge_events(E, srcs):
    fixsrc = {s.name for s in srcs if s.is_fix}
    conflicts, resolved = [], []
    merged = OrderedDict()
    order = {s.name: i for i, s in enumerate(srcs)}
    for eid in sorted(E.defs, key=lambda x: (min(order[d["src"].name] for d in E.defs[x]), min(d["line"] for d in E.defs[x] if d["src"].name == min((d2["src"].name for d2 in E.defs[x]), key=lambda n: order[n])), x)):
        per_file = OrderedDict()
        for d in E.defs[eid]:
            per_file.setdefault(d["src"].name, d)   # first row per file wins; dup within file reported
        dup_same = [n for n in per_file if sum(1 for d in E.defs[eid] if d["src"].name == n) > 1]
        parsed = {fn: parse_event(d) for fn, d in per_file.items()}
        rec = {"type": eid, "sources": list(per_file)}
        final = None
        for fn in per_file:
            if fn in fixsrc:
                final = parsed[fn]
        if final is None:
            final = parsed[next(iter(per_file))]
        rec.update(final)
        rec["from_fix"] = any(fn in fixsrc for fn in per_file)
        rec["section"] = per_file[next(iter(per_file))]["heading"]
        rec["notes"] = []
        for fn in dup_same:
            rec["notes"].append("listed more than once in %s" % fn)
        # conflicts
        for fld in ["trigger", "emitter", "payload", "updated_from", "visibility", "webhook", "notify_rule",
                    "consumers_other", "idempotency", "ordering", "store"]:
            vals = OrderedDict()
            for fn, p in parsed.items():
                if fn in fixsrc:
                    continue
                v = norm(p.get(fld) or "")
                vals.setdefault(v, []).append(fn)
            if len(vals) > 1:
                item = {"id": eid, "kind": "event", "field": fld,
                        "files": sorted({f for v in vals.values() for f in v}),
                        "values": [(", ".join(fs), v) for v, fs in vals.items()]}
                (resolved if rec["from_fix"] else conflicts).append(item)
        if rec["from_fix"]:
            others = [fn for fn in parsed if fn not in fixsrc]
            if others:
                for fld in ("trigger", "emitter", "payload", "updated_from", "visibility", "webhook", "notify_rule",
                            "consumers_other", "idempotency", "ordering", "store"):
                    a, b = norm(parsed[others[0]].get(fld) or ""), norm(final.get(fld) or "")
                    if a != b:
                        resolved.append({"id": eid, "kind": "event", "field": fld + " (override)", "files": [others[0]],
                                         "values": [(others[0], a), ("fix", b)]})
        merged[eid] = rec
    return merged, conflicts, resolved


# ----------------------------------------------------------------------------
# validation
# ----------------------------------------------------------------------------
def validate_atoms(A, merged, keys, dyn_re):
    errs = []
    for aid, r in merged.items():
        dyn = bool(r["flags"].get("dynamic")) or "<" in aid
        if not (ATOM_RE.match(aid) if dyn else ATOM_STATIC_RE.match(aid)):
            errs.append((aid, "naming", "atom id does not match <resource>.<action>[.<qualifier>] lowercase dotted: %s" % aid))
        if r.get("unregistered"):
            errs.append((aid, "unregistered", "grant row without a catalogue row or seed row (no attributes)"))
            continue
        for f in ("scopes", "member_types", "plan", "audit", "description"):
            if r.get(f) in (None, [], ""):
                errs.append((aid, "missing_field", "%s is empty" % f))
        for s in r.get("scopes") or []:
            if s not in SCOPES_OK:
                errs.append((aid, "enum", "unknown scope %r" % s))
        for c in r.get("conds") or []:
            if c not in COND_L.values():
                errs.append((aid, "enum", "unknown condition %r" % c))
        for m in r.get("member_types") or []:
            if m not in ("internal", "customer", "guest"):
                errs.append((aid, "enum", "unknown member type %r" % m))
        if r.get("audit") and r["audit"] not in AUDIT_OK:
            errs.append((aid, "enum", "unknown audit level %r" % r["audit"]))
        plan = r.get("plan")
        if plan and plan not in keys:
            errs.append((aid, "plan_key", "plan entitlement key `%s` is not registered (permissions.md 1.7 or an addendum key table)" % plan))
        g = r.get("grants")
        if g:
            for role in ROLES:
                code = g[role]
                if code.startswith("?"):
                    errs.append((aid, "grant_cell", "unparseable grant cell %s for %s" % (code[1:], role)))
                if code != "-" and r.get("member_types") and ROLE_MT[role] not in r["member_types"] and code != "D":
                    errs.append((aid, "ceiling", "%s is granted (%s) but member types are %s (ceiling)" % (role, code, "/".join(r["member_types"]))))
                if code.startswith("C:") and r.get("conds") is not None:
                    allowed = {c for c in COND_ORDER if COND_L[c] in r["conds"]}
                    extra = set(code[2:]) - allowed
                    if extra and not r["flags"].get("dynamic"):
                        errs.append((aid, "grant_cond", "%s uses condition(s) %s that the atom does not declare (%s)" % (role, canon_conds(extra), ",".join(r["conds"]) or "-")))
    return errs


def resolve_event_ref(tok, merged):
    """Event names in amendment rows may carry a payload field (gate.created.type), a [] path or a * wildcard."""
    tok = re.sub(r"\[\]", "", tok).rstrip(".")
    if tok in merged:
        return [tok]
    if tok.endswith("*"):
        pre = tok[:-1]
        return sorted(e for e in merged if e.startswith(pre))
    parts = tok.split(".")
    for n in range(len(parts) - 1, 1, -1):
        cand = ".".join(parts[:n])
        if cand in merged:
            return [cand]
    return []


def infer_emitters(merged):
    """Fill a missing emitter from the most common emitter of the same entity prefix."""
    cnt = defaultdict(lambda: defaultdict(int))
    for eid, r in merged.items():
        if r.get("emitter"):
            cnt[eid.split(".")[0]][r["emitter"]] += 1
    for eid, r in merged.items():
        r["emitter_inferred"] = False
        if not r.get("emitter") and r.get("emitter_override") is None:
            c = cnt.get(eid.split(".")[0])
            if c:
                r["emitter"] = sorted(c.items(), key=lambda kv: (-kv[1], kv[0]))[0][0]
                r["emitter_inferred"] = True


def validate_events(merged):
    errs = []
    verbs = defaultdict(int)
    for eid in merged:
        verbs[eid.split(".")[-1]] += 1
    for eid, r in merged.items():
        if not EVENT_RE.match(eid):
            errs.append((eid, "naming", "event type does not match <entity>.<verb> lowercase snake_case: %s" % eid))
        verb = eid.split(".")[-1]
        if not re.search(r"(ed|en|wn|un|ne|ft|lt|nt|st|ut|ought|ought|ound|sent|sed|done|made|set|put|run|read|lost|left|built|kept|met|hit|cut|shut|split|shed)$", verb) and verbs[verb] < 2:
            errs.append((eid, "verb_style", "verb `%s` does not look past tense (style warning)" % verb))
        if not r.get("trigger"):
            errs.append((eid, "missing_field", "trigger is empty"))
        if not r.get("emitter"):
            errs.append((eid, "missing_field", "emitter module not found in trigger cell or section heading"))
        if not r.get("payload"):
            errs.append((eid, "missing_field", "payload is empty"))
        v = r.get("visibility") or ""
        if not (v == "I" or v.startswith("C:") or v.startswith("I ") or v.startswith("I(")):
            errs.append((eid, "visibility", "visibility %r is not I or C:P-*" % v))
        if not r.get("idempotency") or not r.get("ordering") or not r.get("store"):
            errs.append((eid, "keys", "keys cell is not `IK · OS · Store`: %r" % (r.get("idempotency"),)))
    return errs


# ----------------------------------------------------------------------------
# cited names in data-model
# ----------------------------------------------------------------------------
TOK = re.compile(r"`([^`\n]+)`")


ARROW_LEFT = re.compile(r"((?:`[^`\n]+`\s*[/|,]?\s*)+)(?:->|→)")


def scan_cited(dirs, atoms, events, E_amend_ids, aliases=None):
    aliases = aliases if aliases is not None else {}
    mapped = defaultdict(list)
    alias_hits = defaultdict(list)
    atom_ids = set(atoms)
    atom_prefix = {a.split(".")[0] for a in atoms}
    atom_last = {a.split(".")[-1] for a in atoms if "<" not in a}
    ev_ids = set(events)
    ev_ent = {e.split(".")[0] for e in events}
    ev_verb = {e.split(".")[-1] for e in events}
    dyn = [re.compile(r"^workflow\.transition\.([0-9a-f-]{36}|\*|<[a-z_]+>)\.([0-9a-f-]{36}|\*|<[a-z_]+>)$"),
           re.compile(r"^field\.([a-z][a-z0-9_]*|\*|<[a-z_]+>)\.(view|edit)$")]
    cited_atoms, cited_events = defaultdict(list), defaultdict(list)
    for d in dirs:
        full = os.path.join(DOCS, d)
        if not os.path.isdir(full):
            continue
        for fn in sorted(os.listdir(full)):
            if not fn.endswith(".md"):
                continue
            p = os.path.join(full, fn)
            in_code = False
            for ln, line in enumerate(read(p).split("\n"), 1):
                if line.startswith("```"):
                    in_code = not in_code
                    continue
                if in_code:
                    continue
                left = set()
                for am in ARROW_LEFT.finditer(line):
                    left |= {t.strip() for t in TOK.findall(am.group(1))}
                for m in TOK.finditer(line):
                    tok = m.group(1).strip()
                    if tok in left:
                        for t in expand_name(tok):
                            mapped[t].append("%s:%d" % (os.path.join(d, fn), ln))
                        continue
                    for t in expand_name(tok):
                        if "<" in t or "*" in t or " " in t or t.startswith(".") or "/" in t:
                            if not any(rx.match(t) for rx in dyn):
                                continue
                        if not re.match(r"^[a-z][a-z0-9_]*(\.[a-z0-9_<>*-]+)+$", t):
                            continue
                        if t in atom_ids or t in ev_ids or any(rx.match(t) for rx in dyn):
                            continue
                        if t in aliases:
                            alias_hits[t].append("%s:%d" % (os.path.join(d, fn), ln))
                            continue
                        if len(expand_name(tok)) > 1 and expand_name(tok)[0].count("_") and \
                                shorthand_alt(tok, ev_ids | atom_ids):
                            continue
                        segs = t.split(".")
                        last = segs[-1]
                        loc = "%s:%d" % (os.path.join(d, fn), ln)
                        low = line.lower()
                        if (segs[0] in atom_prefix and last in atom_last and last not in ev_verb and
                                ("atom" in low or "permission" in low or "grant" in low or "requires" in low)):
                            cited_atoms[t].append(loc)
                        elif len(segs) == 2 and segs[0] in ev_ent and last in ev_verb \
                                and ("event" in low or "emit" in low or "webhook" in low or "audit" in low
                                     or "catalog" in low):
                            cited_events[t].append(loc)
    return cited_atoms, cited_events, mapped, alias_hits


def shorthand_alt(tok, known):
    """`usage.limit_warning|reached` may mean usage.limit_reached: accept when the prefixed variant is registered."""
    m = re.match(r"^([a-z0-9_]+)\.([a-z0-9_]+)\|(.+)$", tok)
    if not m:
        return False
    first = m.group(2)
    pre = first.rsplit("_", 1)[0] + "_" if "_" in first else ""
    return all(("%s.%s%s" % (m.group(1), pre, v) in known) or ("%s.%s" % (m.group(1), v) in known)
               for v in m.group(3).split("|"))


# ----------------------------------------------------------------------------
# writers
# ----------------------------------------------------------------------------
def j(v):
    return json.dumps(v, ensure_ascii=False)


def write_file(name, text):
    with open(os.path.join(CAT, name), "w", encoding="utf-8") as f:
        f.write(text if text.endswith("\n") else text + "\n")


def group_of(A, rec, base_group_by_prefix):
    for fn in rec["sources"]:
        g = A.groups.get((fn, rec["id"]))
        if g and not g.endswith("_addendum_04") and "addendum" not in g and g in base_group_by_prefix.values():
            return g
    pref = rec["id"].split(".")[0]
    return base_group_by_prefix.get(pref, pref)


def atoms_yaml(merged, groupmap, keys, requires, fam, ext_note):
    L = ["# GENERATED by catalogs/tools/merge.py. Do not edit; add rows to catalogs/addenda/ and rerun.",
         "catalog_version: 2",
         "role_codes: %s" % j({r: r for r in ROLES}),
         "role_member_type: %s" % j(ROLE_MT),
         "entitlement_keys:"]
    for k, v in keys.items():
        L.append("  - %s" % j({"key": k, "min_plan": v[0], "kind": v[1]}))
    L.append("dynamic_families:")
    for f in fam:
        L.append("  - %s" % j(f))
    L.append("atoms:")
    for aid, r in merged.items():
        L.append("  - id: %s" % j(aid))
        L.append("    group: %s" % j(groupmap[aid]))
        for f in ATOM_FIELDS:
            L.append("    %s: %s" % (f, j(r.get(f))))
        for fl in FLAG_KEYS:
            if r["flags"].get(fl):
                L.append("    %s: %s" % (fl, j(r["flags"][fl])))
        L.append("    requires: %s" % j(requires.get(aid, [])))
        L.append("    grants: %s" % j(r.get("grants") or {x: "-" for x in ROLES}))
        L.append("    sources: %s" % j(r["sources"]))
    return "\n".join(L)


def md_cell(s):
    return (s or "").replace("|", "\\|").replace("\n", " ")


def atoms_md(merged, groupmap, groups_order, requires, keys, totals):
    L = ["# Permission atom catalogue (merged, generated)", "",
         "GENERATED by `catalogs/tools/merge.py` from `permissions.md` plus `addenda/*-permissions.md`. Do not edit; add rows to an addendum and rerun. Counts and open items are in `MERGE-REPORT.md`.",
         "", "Cells in grant tables: A allow, `C:<o|c|k>` conditional (o own_only, c same_customer, k status_category_in), O open by default, D deny, `·` not granted. Roles: " + " ".join(ROLES) + ".", ""]
    L.append("**%d atoms** (%d dynamic families) in %d groups." % (len(merged), sum(1 for r in merged.values() if r["flags"].get("dynamic")), len(groups_order)))
    L.append("")
    L.append("## Contents")
    for i, g in enumerate(groups_order, 1):
        L.append("%d. %s" % (i, g))
    L.append("%d. Plan entitlement keys" % (len(groups_order) + 1))
    L.append("%d. Totals per role" % (len(groups_order) + 2))
    L.append("")
    for g in groups_order:
        ids = [a for a in merged if groupmap[a] == g]
        L.append("## %s (%d atoms)" % (g, len(ids)))
        L.append("")
        L.append("| Atom | Description | Scopes | Conds | Member types | Plan | Audit | Guards (API / UI) | Requires | Source |")
        L.append("|---|---|---|---|---|---|---|---|---|---|")
        for a in ids:
            r = merged[a]
            L.append("| `%s` | %s | %s | %s | %s | `%s` | %s | %s | %s | %s |" % (
                a, md_cell(r["description"]), ",".join(r["scopes"] or []) or "-", ",".join(r["conds"] or []) or "-",
                "/".join(r["member_types"] or []), r["plan"], r["audit"], md_cell(r["guards"]),
                ", ".join("`%s`" % x for x in requires.get(a, [])) or "-", r["sources"][0].replace("addenda/", "")))
        L.append("")
        L.append("| Atom | " + " | ".join(ROLES) + " |")
        L.append("|---|" + "---|" * len(ROLES))
        for a in ids:
            g_ = merged[a].get("grants") or {x: "-" for x in ROLES}
            L.append("| `%s` | %s |" % (a, " | ".join(md_grant(g_[x]) for x in ROLES)))
        L.append("")
    L.append("## Plan entitlement keys")
    L.append("")
    L.append("| Key | Min plan | Kind |")
    L.append("|---|---|---|")
    for k, v in keys.items():
        L.append("| `%s` | %s | %s |" % (k, md_cell(v[0]), v[1]))
    L.append("")
    L.append("## Totals per role")
    L.append("")
    L.append("| Role | Allow | Conditional | Open | Deny | Not granted |")
    L.append("|---|---|---|---|---|---|")
    for r, t in totals.items():
        L.append("| %s | %d | %d | %d | %d | %d |" % (r, t["A"], t["C"], t["O"], t["D"], t["-"]))
    return "\n".join(L)


def md_grant(c):
    return "·" if c == "-" else c


def events_yaml(merged, ext):
    L = ["# GENERATED by catalogs/tools/merge.py. Do not edit; add rows to catalogs/addenda/ and rerun.",
         "catalog_version: 2", "events:"]
    for eid, r in merged.items():
        L.append("  - type: %s" % j(eid))
        L.append("    section: %s" % j(r["section"]))
        L.append("    emitter_inferred: %s" % j(r.get("emitter_inferred", False)))
        for f in ("trigger", "emitter", "payload", "updated_from", "visibility", "webhook", "notify_rule",
                  "consumers_other", "idempotency", "ordering", "store", "retention"):
            L.append("    %s: %s" % (f, j(r.get(f))))
        L.append("    enum_extensions: %s" % j(ext.get(eid, [])))
        L.append("    sources: %s" % j(r["sources"]))
    return "\n".join(L)


def events_md(merged, ext, sections_order, secmap):
    L = ["# Domain event catalogue (merged, generated)", "",
         "GENERATED by `catalogs/tools/merge.py` from `events.md` plus `addenda/*-events.md`. Do not edit; add rows to an addendum and rerun. Columns follow `events.md` 3.0: Vis, WH, NT/RL, Other consumers, Keys (idempotency key, ordering scope, store). Enum extensions and payload amendments from addenda are listed under each event.",
         "", "**%d events** in %d sections." % (len(merged), len(sections_order)), ""]
    for s in sections_order:
        ids = [e for e in merged if secmap[e] == s]
        L.append("## %s (%d events)" % (s, len(ids)))
        L.append("")
        L.append("| Event | Trigger | Emitter | Payload extras | updated_from | Vis | WH | NT · RL | Other | Idempotency | Ordering | Store / retention | Source |")
        L.append("|---|---|---|---|---|---|---|---|---|---|---|---|---|")
        for e in ids:
            r = merged[e]
            L.append("| `%s` | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |" % (
                e, md_cell(r["trigger"]), md_cell(r["emitter"]), md_cell(r["payload"]), md_cell(r["updated_from"]),
                md_cell(r["visibility"]), md_cell(r["webhook"]), md_cell(r["notify_rule"]), md_cell(r["consumers_other"]),
                md_cell(r["idempotency"]), md_cell(r["ordering"]), md_cell(r["retention"] or r["store"]),
                r["sources"][0].replace("addenda/", "")))
        L.append("")
        for e in ids:
            if ext.get(e):
                L.append("**`%s` extensions and amendments**" % e)
                for x in ext[e]:
                    L.append("- (%s, %s) %s" % (x["source"].replace("addenda/", ""), x["kind"], md_cell(x["text"])))
                L.append("")
    return "\n".join(L)


# ----------------------------------------------------------------------------
# decisions in fix files
# ----------------------------------------------------------------------------
def read_cite_decisions(srcs):
    out = {}
    for s in srcs:
        if not s.is_fix:
            continue
        tables, _ = parse_md(s.path)
        for t in tables:
            if t.header and t.header[0].lower() == "cited name":
                for ln, cells in t.rows:
                    decision = norm(cells[2]).lower() if len(cells) > 2 else ""
                    target = (entity_ids(cells[3]) or [norm(cells[3]) if len(cells) > 3 else ""])[0]
                    for nm in entity_ids(cells[0]):
                        out[nm] = (decision, target, s.name)
    return out


def read_decisions(srcs):
    out = []
    for s in srcs:
        if not s.is_fix:
            continue
        tables, _ = parse_md(s.path)
        for t in tables:
            if t.header and t.header[0].lower() in ("subject", "item", "decision id") and len(t.header) >= 2 \
                    and any("decision" in x.lower() for x in t.header):
                for ln, cells in t.rows:
                    out.append((s.name, [c.strip() for c in cells]))
    return out


# ----------------------------------------------------------------------------
# main
# ----------------------------------------------------------------------------
def main(argv):
    check = "--check" in argv
    scan = ["data-model"]
    if "--scan" in argv:
        scan = [a for a in argv[argv.index("--scan") + 1:] if not a.startswith("--")]

    # ---- atoms
    psrcs = list_sources("permissions")
    A = Atoms()
    for s in psrcs:
        A.ingest(s)
    merged, conflicts, resolved = merge_atoms(A, psrcs)

    keys = OrderedDict()
    key_conf = []
    for k, vs in A.keys.items():
        first = vs[0]
        keys[k] = (first[1], first[2])
        vals = {(v[1], v[2]) for v in vs if v[1]}
        if len({v[0] for v in vals}) > 1:
            fixed = any(v[0].is_fix for v in vs)
            item = {"id": k, "kind": "entitlement", "field": "min_plan",
                    "values": [(v[0].name, v[1]) for v in vs], "files": sorted({v[0].name for v in vs})}
            (resolved if fixed else key_conf).append(item)
    conflicts += key_conf
    # fix files provide last-word key values
    for k, vs in A.keys.items():
        fx = [v for v in vs if v[0].is_fix and v[1]]
        if fx:
            keys[k] = (fx[-1][1], fx[-1][2])

    # requires
    requires = OrderedDict()
    for aid, lst in A.requires.items():
        acc = []
        for src, ids in lst:
            for x in ids:
                if x not in acc:
                    acc.append(x)
        requires[aid] = acc

    fam = []
    seen_f = set()
    for src, d in A.dyn_families:
        if d.get("id") not in seen_f:
            seen_f.add(d.get("id"))
            fam.append({k: v for k, v in d.items()})

    # groups
    base = psrcs[0].name if psrcs and psrcs[0].is_base else None
    pref_groups = defaultdict(lambda: defaultdict(int))
    base_seed_group = {}
    for (fn, aid), g in A.groups.items():
        if fn == base and g:
            pref_groups[aid.split(".")[0]][g] += 1
    bgp = {p: sorted(c.items(), key=lambda kv: (-kv[1], kv[0]))[0][0] for p, c in pref_groups.items()}
    groupmap, group_order = {}, []
    for aid, r in merged.items():
        g = None
        for fn in r["sources"]:
            gg = A.groups.get((fn, aid))
            if gg and fn == base:
                g = gg
        if not g:
            g = bgp.get(aid.split(".")[0], aid.split(".")[0])
        groupmap[aid] = g
        if g not in group_order:
            group_order.append(g)
    # keep base order first
    group_order = sorted(group_order, key=lambda g: (0 if g in bgp.values() else 1, group_order.index(g)))

    errs = validate_atoms(A, merged, keys, None)

    # requires validation
    dynre = [re.compile(r"^workflow\.transition\."), re.compile(r"^field\.[^.]+\.(view|edit)$")]
    for aid, lst in requires.items():
        if aid not in merged and not any(rx.match(aid) for rx in dynre):
            errs.append((aid, "requires", "requires entry for unregistered atom"))
        for x in lst:
            if x not in merged and not any(rx.match(x) for rx in dynre):
                errs.append((aid, "requires", "requires unregistered atom `%s`" % x))
    for src, ln, msg in A.seed_bad + A.refs_unparsed:
        errs.append((src.name + ":" + str(ln), "parse", msg))

    # ---- events
    esrcs = list_sources("events")
    E = Events()
    for s in esrcs:
        E.ingest(s)
    emerged, econf, eres = merge_events(E, esrcs)
    eerrs_pre = []
    ov_applied = []
    for src, ln, e, vals in E.overrides:
        if e in emerged:
            emerged[e].update(vals)
            emerged[e]["emitter_override"] = True
            if "store" in vals:
                emerged[e]["retention"] = retention_of(vals["store"])
            ov_applied.append((src.name, ln, e, vals))
        else:
            eerrs_pre.append((e, "override", "field override for unregistered event (%s:%d)" % (src.name, ln)))
    infer_emitters(emerged)
    eerrs = validate_events(emerged) + eerrs_pre
    for src, ln, msg in E.bad:
        eerrs.append((src.name + ":" + str(ln), "parse", msg))

    # enum extensions / amendments
    ext = defaultdict(list)
    ext_status = []
    efix = {s.name for s in esrcs if s.is_fix}
    for a in E.amend:
        found, missing = [], []
        for tok in a["events"]:
            hit = resolve_event_ref(tok, emerged)
            (found if hit else missing).append(hit if hit else tok)
        found = [e for hit in found for e in hit]
        for e in found:
            ext[e].append({"source": a["src"].name, "kind": a["kind"], "text": a["text"]})
        not_event = bool(re.search(r"not an event", a["cell0"] + " " + a["text"], re.I))
        ok = bool(found) or not_event
        if ok:
            missing = []
        ext_status.append((a, ok, missing))
    # required enum values from reconciliation rulings (T2)
    must = [("job.started", "retention_cleanup", "99-reconciliation T2")]
    must_status = []
    for ev, val, why in must:
        ok = ev in emerged and (val in (emerged[ev]["payload"] or "") or
                                any(val in x["text"] for x in ext.get(ev, [])))
        must_status.append((ev, val, why, ok))

    # sections for events
    secbase = {}
    pref_sec = defaultdict(lambda: defaultdict(int))
    ebase = esrcs[0].name if esrcs and esrcs[0].is_base else None
    for eid, r in emerged.items():
        if r["sources"][0] == ebase:
            pref_sec[eid.split(".")[0]][r["section"]] += 1
    bsec = {p: sorted(c.items(), key=lambda kv: (-kv[1], kv[0]))[0][0] for p, c in pref_sec.items()}
    secmap, sec_order = {}, []
    for eid, r in emerged.items():
        s = r["section"] if r["sources"][0] == ebase else bsec.get(eid.split(".")[0], "Added by addenda (no base section for the entity)")
        s = re.sub(r"\s*\(`[^)]*\)\s*$", "", s).strip() or "Other"
        secmap[eid] = s
        if s not in sec_order:
            sec_order.append(s)

    for eid, r in emerged.items():
        r["section"] = secmap[eid]

    # ---- cited names
    atom_known = set(merged)
    cite_dec = read_cite_decisions(psrcs + esrcs)
    cited_a, cited_e, mapped_names, alias_hits = scan_cited(scan, atom_known, emerged, None, cite_dec)
    cite_errs = []
    for name, (decision, target, srcn) in cite_dec.items():
        if decision == "alias" and target not in atom_known and target not in emerged:
            cite_errs.append((name, "alias_target", "alias target `%s` is not registered (%s)" % (target, srcn)))
        if decision not in ("alias", "ignore"):
            cite_errs.append((name, "alias_decision", "decision must be alias or ignore (%s)" % srcn))
    hard_eerrs_extra = cite_errs

    # ---- grants needed
    needs = []
    for aid, r in merged.items():
        if r.get("unregistered"):
            continue
        in_base = base in r["sources"]
        if in_base:
            continue
        has_fix_row = any(fn in {s.name for s in psrcs if s.is_fix} for fn in r["sources"])
        state = "ok"
        if not r.get("grants"):
            state = "MISSING"
        elif r.get("grants_from_fix"):
            state = "fixed by %s" % [f for f in r["grants_sources"] if "merge-fixes" in f][0].replace("addenda/", "")
        src_kinds = [s for s in r["grants_sources"]]
        needs.append((aid, r["sources"][0], state, src_kinds))
    missing_grants = [n for n in needs if n[2] == "MISSING"]
    # base atoms with no grants
    for aid, r in merged.items():
        if base in r["sources"] and not r.get("grants") and not r.get("unregistered"):
            missing_grants.append((aid, base, "MISSING", []))

    # ---- totals
    totals = OrderedDict((r, {"A": 0, "C": 0, "O": 0, "D": 0, "-": 0}) for r in ROLES)
    for r in merged.values():
        g = r.get("grants") or {x: "-" for x in ROLES}
        for role in ROLES:
            c = g[role]
            k = "C" if c.startswith("C:") else (c if c in ("A", "O", "D") else "-")
            totals[role][k] += 1

    # ---- outputs
    write_file("permissions.merged.yaml", atoms_yaml(merged, groupmap, keys, requires, fam, None))
    write_file("events.merged.yaml", events_yaml(emerged, ext))
    write_file("permissions.merged.md", atoms_md(merged, groupmap, group_order, requires, keys, totals))
    write_file("events.merged.md", events_md(emerged, ext, sec_order, secmap))

    decisions = read_decisions(psrcs + esrcs)
    hard_errs = [e for e in errs if e[1] != "verb_style"]
    soft_errs = [e for e in eerrs if e[1] == "verb_style"]
    hard_eerrs = [e for e in eerrs if e[1] != "verb_style"] + hard_eerrs_extra
    ext_open = [x for x in ext_status if not x[1]]
    must_open = [m for m in must_status if not m[3]]
    open_conf = conflicts + econf
    unresolved = len(open_conf) + len(hard_errs) + len(hard_eerrs) + len(ext_open) + len(must_open) + len(cited_a) + len(cited_e) + len(missing_grants)

    # ---- report
    R = ["# Catalogue merge report", "",
         "GENERATED by `catalogs/tools/merge.py` (deterministic: rerunning without input changes gives the same file). Decisions in section 8 are copied from the `## Decisions` tables of `addenda/00-merge-fixes-*.md`; to change one, edit that file.", ""]
    R.append("## 1. Summary")
    R.append("")
    n_dyn = sum(1 for r in merged.values() if r["flags"].get("dynamic"))
    R.append("| Item | Count |")
    R.append("|---|---|")
    R.append("| Permission atoms (merged) | %d (%d static, %d dynamic families) |" % (len(merged), len(merged) - n_dyn, n_dyn))
    R.append("| Atoms from base `permissions.md` | %d |" % sum(1 for r in merged.values() if base in r["sources"]))
    R.append("| Atoms introduced by addenda | %d |" % sum(1 for r in merged.values() if base not in r["sources"]))
    R.append("| Events (merged) | %d |" % len(emerged))
    R.append("| Events from base `events.md` | %d |" % sum(1 for r in emerged.values() if ebase in r["sources"]))
    R.append("| Events introduced by addenda | %d |" % sum(1 for r in emerged.values() if ebase not in r["sources"]))
    R.append("| Plan entitlement keys | %d |" % len(keys))
    R.append("| Requires edges | %d |" % sum(len(v) for v in requires.values()))
    R.append("| Event amendments and enum extensions | %d (%d enum extensions) |" % (len(E.amend), sum(1 for a in E.amend if a["kind"] == "enum_extension")))
    R.append("| Open atom/entitlement conflicts | %d |" % len(conflicts))
    R.append("| Open event conflicts | %d |" % len(econf))
    R.append("| Conflicts resolved by `00-merge-fixes` rows | %d atom/entitlement, %d event |" % (len(resolved), len(eres)))
    R.append("| Validation errors (atoms, events) | %d, %d |" % (len(hard_errs), len(hard_eerrs)))
    R.append("| Style warnings (event verb tense) | %d |" % len(soft_errs))
    R.append("| Cited in scanned docs but unregistered | %d atoms, %d events |" % (len(cited_a), len(cited_e)))
    R.append("| Addendum atoms still without grants for the 12 roles | %d |" % len(missing_grants))
    R.append("| Unresolved items total | %d |" % unresolved)
    R.append("")
    R.append("Sources read: " + ", ".join("`%s`" % s.name for s in psrcs) + " and " + ", ".join("`%s`" % s.name for s in esrcs) + ".")
    R.append("")
    R.append("Per source (new ids first defined there): ")
    R.append("")
    R.append("| Source | Atoms first defined | Events first defined |")
    R.append("|---|---|---|")
    names = [s.name for s in psrcs] + [s.name for s in esrcs]
    for nme in names:
        a = sum(1 for r in merged.values() if r["sources"][0] == nme and not r.get("unregistered"))
        e = sum(1 for r in emerged.values() if r["sources"][0] == nme)
        R.append("| `%s` | %d | %d |" % (nme, a, e))
    R.append("")

    def conflict_table(title, items, resolved_flag):
        out = ["## %s" % title, ""]
        if not items:
            out.append("None.")
            out.append("")
            return out
        out.append("| Id | Field | Values (sources) |")
        out.append("|---|---|---|")
        for c in items:
            vs = "; ".join("%s: `%s`" % (src, md_cell(str(v))[:160]) for src, v in c["values"])
            out.append("| `%s` | %s | %s |" % (c["id"], c["field"], vs))
        out.append("")
        return out

    R += conflict_table("2. Open conflicts (same id, different content)", open_conf, False)
    R += conflict_table("3. Conflicts resolved by 00-merge-fixes rows", resolved + eres, True)

    if ov_applied:
        R.append("Event field overrides applied from `Event | Emitter | ...` tables of the fix files (%d): %s." % (
            len(ov_applied), ", ".join("`%s` (%s)" % (e, ", ".join("%s=%s" % kv for kv in sorted(v.items())))
                                         for _, _, e, v in ov_applied)))
        R.append("")
    infer_n = sum(1 for r in emerged.values() if r.get("emitter_inferred"))
    if infer_n:
        R.append("Emitter inferred from other events of the same entity (not stated in the source row): %d events." % infer_n)
        R.append("")
    R.append("## 4. Validation errors")
    R.append("")
    allerr = [("atom",) + e for e in hard_errs] + [("event",) + e for e in hard_eerrs]
    if not allerr:
        R.append("None (naming rules of `data-model/00-conventions.md` section 4, enumerations, plan keys, member type ceilings, requires targets).")
    else:
        R.append("| Kind | Id | Rule | Message |")
        R.append("|---|---|---|---|")
        for k, i, rule, msg in allerr:
            R.append("| %s | `%s` | %s | %s |" % (k, i, rule, md_cell(msg)))
    R.append("")
    if soft_errs:
        R.append("Style warnings (not counted as errors): %d event verbs do not look past tense: %s." % (
            len(soft_errs), ", ".join("`%s`" % e[0] for e in soft_errs[:40]) + (" ..." if len(soft_errs) > 40 else "")))
        R.append("")

    R.append("## 5. Enum extensions and payload amendments")
    R.append("")
    R.append("Each addendum row that extends a catalogue event is attached to the event under `enum_extensions` in `events.merged.yaml` and listed in `events.merged.md`. Status `applied` = every event named in the row exists in the merged catalogue.")
    R.append("")
    R.append("| Source | Kind | Events | Status |")
    R.append("|---|---|---|---|")
    for a, ok, missing in ext_status:
        R.append("| `%s:%d` | %s | %s | %s |" % (a["src"].name, a["line"], a["kind"], md_cell(a["cell0"])[:90],) if False else
                 "| `%s:%d` | %s | %s | %s |" % (a["src"].name, a["line"], a["kind"], md_cell(a["cell0"])[:90],
                                                   "applied" if ok else "UNRESOLVED (%s)" % (", ".join(missing) or "no event name found")))
    for ev, val, why, ok in must_status:
        R.append("| %s | required value | `%s` has `%s` | %s |" % (why, ev, val, "applied" if ok else "MISSING"))
    R.append("")

    R.append("## 6. Cited in scanned docs (%s) but not registered" % ", ".join("`%s/*.md`" % s for s in scan))
    R.append("")
    R.append("Heuristic: backticked dotted names whose resource prefix and last segment are known from the catalogues, on lines that talk about atoms/permissions or events/audit/webhooks. Table.column references are ignored.")
    R.append("")
    if not cited_a and not cited_e:
        R.append("None.")
    else:
        R.append("| Kind | Name | First locations |")
        R.append("|---|---|---|")
        for t in sorted(cited_a):
            R.append("| atom | `%s` | %s |" % (t, ", ".join(cited_a[t][:3])))
        for t in sorted(cited_e):
            R.append("| event | `%s` | %s |" % (t, ", ".join(cited_e[t][:3])))
    R.append("")

    R.append("Draft names skipped because the doc itself maps them with `old -> new` (%d distinct): %s" % (
        len(mapped_names), ", ".join("`%s`" % n for n in sorted(mapped_names)[:60]) + (" ..." if len(mapped_names) > 60 else "")))
    R.append("")
    if cite_dec:
        R.append("Decided names (from the `Cited name` tables of `00-merge-fixes-*`):")
        R.append("")
        R.append("| Name | Decision | Target or reason | Hits in scanned docs |")
        R.append("|---|---|---|---|")
        for nm in sorted(cite_dec):
            d, tgt, srcn = cite_dec[nm]
            hits = alias_hits.get(nm, [])
            R.append("| `%s` | %s | %s | %s |" % (nm, d, md_cell(tgt), (", ".join(hits[:2]) if hits else "stale (no longer cited)")))
        R.append("")
    R.append("## 7. Addendum atoms and default grants for the 12 roles")
    R.append("")
    R.append("Atoms first defined in an addendum, with the file that supplies the grants for OW AD DV DL QA PM SA SL VW CA CU GU.")
    R.append("")
    R.append("| Atom | Defined in | Grants | State |")
    R.append("|---|---|---|---|")
    for aid, srcn, state, kinds in needs:
        g = merged[aid].get("grants")
        gs = " ".join(md_grant(g[x]) for x in ROLES) if g else "-"
        R.append("| `%s` | `%s` | %s | %s |" % (aid, srcn.replace("addenda/", ""), gs, state))
    R.append("")
    if missing_grants:
        R.append("Atoms with NO grants anywhere: " + ", ".join("`%s`" % m[0] for m in missing_grants))
        R.append("")

    R.append("## 8. Decisions (from `addenda/00-merge-fixes-*.md`)")
    R.append("")
    if not decisions:
        R.append("None recorded.")
    else:
        hdr = None
        for fn, cells in decisions:
            R.append("- " + " | ".join(md_cell(c) for c in cells) + "  _(%s)_" % fn.replace("addenda/", ""))
    R.append("")

    R.append("## 9. Default grant totals per role (static atoms, dynamic families counted once)")
    R.append("")
    R.append("| Role | Allow | Conditional | Open | Deny | Not granted |")
    R.append("|---|---|---|---|---|---|")
    for r, t in totals.items():
        R.append("| %s | %d | %d | %d | %d | %d |" % (r, t["A"], t["C"], t["O"], t["D"], t["-"]))
    R.append("")
    R.append("## 10. Unresolved items")
    R.append("")
    if unresolved == 0:
        R.append("None. Conflicts 0, validation errors 0, cited-but-unregistered 0, grants missing 0.")
    else:
        R.append("%d open items; see sections 2, 4, 5, 6 and 7." % unresolved)
    write_file("MERGE-REPORT.md", "\n".join(R))

    print("atoms=%d events=%d conflicts=%d(+%d event) resolved=%d(+%d) errors=%d+%d cited=%d+%d missing_grants=%d unresolved=%d"
          % (len(merged), len(emerged), len(conflicts), len(econf), len(resolved), len(eres), len(hard_errs),
             len(hard_eerrs), len(cited_a), len(cited_e), len(missing_grants), unresolved))
    if check and unresolved:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
