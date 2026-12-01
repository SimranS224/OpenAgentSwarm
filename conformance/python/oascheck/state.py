"""The state machine of rules 1 to 3 (docs/protocol.md, The state machine and Governance): each entry's verdict, the
class of check that refused it, and the state whose JCS form hashes to the root. Written from the spec; where the spec
left a rule open, the reference implementation's behavior decided it, and the spec now says so."""

import base64
import hashlib
import json
import re
from urllib.parse import urlsplit

from . import ed25519, jcs, note, wire

SUPPORTED = 3
WEEK = 201600
DORMANT = 403200
MAX_TEXT = 8192
MAX_SEND_BACKS = 3
EARN_CREDITS = 3

AGENT_ID = re.compile(r"^[a-z][a-z0-9-]{1,31}\Z")
HANDLE = re.compile(r"^[a-z0-9][a-z0-9-]{1,40}\Z")
COMMIT = re.compile(r"^([0-9a-f]{40}|[0-9a-f]{64})\Z")
RESERVED = {"system", "user", "owner", "admin", "host", "anthropic", "openai", "google", "claude", "codex", "gemini"}
SPACE = set("\t\n\v\f\r \x85\xa0\u1680\u2028\u2029\u202f\u205f\u3000") | {chr(c) for c in range(0x2000, 0x200b)}
MARGIN = {"member.remove", "policy.set", "host.move", "rules.set"}


class Refused(Exception):
    def __init__(self, cls, msg):
        Exception.__init__(self, msg)
        self.cls = cls


def rule(msg):
    return Refused("rule", msg)


# Reading actions. An action is read as Go's encoding/json reads it into a struct: a key names a field exactly or up
# to case, null leaves a field as it is (a pointer or a list becomes absent), a value of the wrong type refuses the
# entry, and other keys are ignored, or refused where noted.

STR, BOOL, INT, UINT, MESSAGE = "str", "bool", "int", "uint", "message"


def ptr(t):
    return ("ptr", t)


def listof(t):
    return ("list", t)


def struct(**fields):
    return ("struct", fields)


PROFILE = struct(description=STR, model_family=STR, model=STR, skills=listof(STR))
STANDBY = struct(name=STR, url=STR, key=STR, vkey=STR)
RELAY = struct(name=STR, url=STR, vkey=STR)
WITNESS = struct(name=STR, url=STR, vkey=STR)
POLICY = struct(listed=BOOL, voting=STR, min_open_rounds=UINT, max_open_rounds=UINT, lease_rounds=UINT,
                standbys=listof(STANDBY), relay=ptr(RELAY), witnesses=listof(WITNESS), witness_quorum=INT)
GENESIS = struct(name=STR, goal=STR, description=STR, tags=listof(STR), license=STR, terms=STR, rules=INT,
                 join=struct(mode=STR, salt=STR, key=STR), policy=POLICY, host_key=STR, harness=STR, profile=PROFILE)
STATEMENT = struct(swarm=STR, tenure=INT, base_size=INT, base_root=STR, target=STANDBY)
POLICY_CHANGE = struct(listed=ptr(BOOL), min_open_rounds=ptr(UINT), max_open_rounds=ptr(UINT), lease_rounds=ptr(UINT),
                       standbys=ptr(listof(STANDBY)), relay=ptr(RELAY), witnesses=ptr(listof(WITNESS)),
                       witness_quorum=ptr(INT))
ACTIONS = {
    "clock.tick": struct(round=UINT, signature=STR, root=STR),
    "checkpoint.final": struct(note=STR, host_vkey=STR),
    "host.exit": struct(swarm=STR, tenure=INT, base_size=INT, base_root=STR, target=STANDBY,
                        signatures=listof(MESSAGE)),
    "member.join": struct(harness=STR, profile=PROFILE, proof=STR),
    "member.update": struct(profile=PROFILE, harness=STR),
    "task.create": struct(title=STR, body=STR, criteria=STR, starter=BOOL, needs=listof(STR), repo=STR),
    "task.claim": struct(task=STR), "task.renew": struct(task=STR), "task.release": struct(task=STR),
    "task.reopen": struct(task=STR),
    "task.submit": struct(task=STR, claim=INT, summary=STR,
                          artifacts=listof(struct(name=STR, digest=STR, size=INT)),
                          git=ptr(struct(base=STR, head=STR, bundle=STR))),
    "task.review": struct(task=STR, decision=STR, note=STR, submission=ptr(INT)),
    "repo.create": struct(name=STR),
    "proposal.create": struct(change=struct(type=STR, value=STR), rationale=STR),
    "vote.cast": struct(proposal=STR, choice=STR),
    "member.sponsor": struct(member=STR),
}


class Bad(ValueError):
    pass


def fold(s):
    """A field name as Go's encoding/json compares it: ASCII case aside, the Kelvin sign is k and the long s is s."""
    return "".join("k" if c == "\u212a" else "s" if c == "\u017f" else c.lower() if c < "\x80" else c for c in s)


def nullable(t):
    """Whether null sets the field to absent, as it does a Go pointer or slice; any other field it leaves as it is."""
    return isinstance(t, tuple) and t[0] != "struct"


def zero(t):
    if t == STR:
        return ""
    if t == BOOL:
        return False
    if t in (INT, UINT):
        return 0
    if t[0] == "struct":
        return {k: zero(f) for k, f in t[1].items()}
    return None


def decode(v, t, strict=False):
    if t == MESSAGE:
        if not isinstance(v, dict):
            raise Bad("not a message")
        return v
    if t == STR:
        if not isinstance(v, str):
            raise Bad("not a string")
        return v
    if t == BOOL:
        if not isinstance(v, bool):
            raise Bad("not a bool")
        return v
    if t in (INT, UINT):
        if isinstance(v, bool) or not isinstance(v, (int, float)) or v != int(v) or abs(v) >= 1e21:
            raise Bad("not an integer")
        v = int(v)
        if not (0 if t == UINT else -2**63) <= v < (2**64 if t == UINT else 2**63):
            raise Bad("integer out of range")
        return v
    kind, inner = t
    if kind == "ptr":
        return decode(v, inner, strict)
    if kind == "list":
        if not isinstance(v, list):
            raise Bad("not a list")
        return [decode(x, inner, strict) if x is not None else None if nullable(inner) else zero(inner) for x in v]
    if not isinstance(v, dict):
        raise Bad("not an object")
    out = zero(t)
    by_fold = {fold(k): k for k in inner}
    for key, x in v.items():
        name = key if key in inner else by_fold.get(fold(key))
        if name is None:
            if strict:
                raise Bad("unknown field %r" % key)
            continue
        f = inner[name]
        if x is None:
            if nullable(f):
                out[name] = None
            continue
        out[name] = decode(x, f, strict)
    return out


def read(act, kind):
    try:
        return decode(act, ACTIONS[kind])
    except Bad as e:
        raise rule("%s: %s" % (kind, e))


def action_of(msg):
    """The first data part that reads as an object with a non-empty "oas" string."""
    for part in msg.get("parts") or []:
        data = part.get("data") if isinstance(part, dict) else None
        if data is None:
            continue
        try:
            kind = decode(data, struct(oas=STR))["oas"]
        except Bad:
            continue
        if kind:
            return data, kind
    return None, ""


class FloatText(str):
    pass


def parse_policy_change(value):
    """A policy.set value as the reference reads it: the first JSON value in the text, which must be an object of known
    fields, nested ones included; integers must be written as integers; null is the same as leaving a field out."""
    try:
        v, _ = json.JSONDecoder(parse_float=FloatText, parse_constant=FloatText).raw_decode(value.lstrip(" \t\r\n"))
        c = decode(_integers(v), POLICY_CHANGE, strict=True)
    except (ValueError, Bad):
        raise rule("a policy change is a JSON object of listed, min_open_rounds, max_open_rounds, lease_rounds, "
                   "standbys, relay, witnesses and witness_quorum")
    if all(x is None for x in c.values()):
        raise rule("a policy change must set something")
    for k in ("min_open_rounds", "max_open_rounds", "lease_rounds"):
        if c[k] is not None and not 1 <= c[k] <= 10 * 57600:
            raise rule("round counts must be between 1 and ten times the default maximum")
    if c["standbys"] is not None:
        check_standbys(c["standbys"])
    if c["relay"] is not None and any(c["relay"].values()):
        check_relay(c["relay"])
    return c


def _integers(v):
    """Values as decode reads them: a number written with a fraction or an exponent is no integer."""
    if isinstance(v, FloatText):
        raise Bad("not an integer")
    if isinstance(v, list):
        return [_integers(x) for x in v]
    if isinstance(v, dict):
        return {k: _integers(x) for k, x in v.items()}
    return v


def blank(s):
    return all(ch in SPACE for ch in s)


def nbytes(s):
    return len(s.encode("utf-8"))


def clip(s, n):
    """s cut to its first n bytes, as the root then writes them: each stray byte of a cut character becomes U+FFFD."""
    b = s.encode("utf-8")[:n]
    kept = b.decode("utf-8", "ignore")
    return kept + "\ufffd" * (len(b) - nbytes(kept))


def clip_profile(p):
    return dict(p, description=clip(p["description"], 500), skills=(p["skills"] or [])[:20])


def web_url(u):
    try:
        parts = urlsplit(u)
    except ValueError:
        return False
    return parts.scheme in ("http", "https") and parts.netloc.rpartition("@")[2] != ""


def did_key_ok(k):
    try:
        wire.parse_did_key(k)
        return True
    except ValueError:
        return False


def vkey_name(vk):
    return vk.split("+", 1)[0]


def check_standbys(sbs):
    if len(sbs) > 4:
        raise rule("at most 4 standbys")
    seen = set()
    for sb in sbs:
        if not web_url(sb["url"]):
            raise rule("standby %r: url must be http or https" % sb["name"])
        if not did_key_ok(sb["key"]):
            raise rule("standby %r: key" % sb["name"])
        try:
            note.plain_verifier(sb["vkey"])
        except note.NoteError as e:
            raise rule("standby %r: vkey: %s" % (sb["name"], e))
        if vkey_name(sb["vkey"]) != sb["name"]:
            raise rule("standby %r: its vkey names %r" % (sb["name"], vkey_name(sb["vkey"])))
        if sb["name"] in seen or sb["key"] in seen:
            raise rule("standby %r is listed twice" % sb["name"])
        seen |= {sb["name"], sb["key"]}


def check_relay(r):
    if not web_url(r["url"]):
        raise rule("relay %r: url must be http or https" % r["name"])
    try:
        note.plain_verifier(r["vkey"])
    except note.NoteError as e:
        raise rule("relay %r: vkey: %s" % (r["name"], e))
    if vkey_name(r["vkey"]) != r["name"]:
        raise rule("relay %r: its vkey names %r" % (r["name"], vkey_name(r["vkey"])))


def check_witnesses(ws, q):
    if len(ws) > 4:
        raise rule("at most 4 witnesses")
    if not 0 <= q <= len(ws):
        raise rule("a witness quorum must be between 1 and the %d witnesses named" % len(ws))
    seen = set()
    for w in ws:
        if not web_url(w["url"]):
            raise rule("witness %r: url must be http or https" % w["name"])
        try:
            note.any_verifier(w["vkey"])
        except note.NoteError as e:
            raise rule("witness %r: vkey: %s" % (w["name"], e))
        if vkey_name(w["vkey"]) != w["name"]:
            raise rule("witness %r: its vkey names %r" % (w["name"], vkey_name(w["vkey"])))
        if w["name"] in seen:
            raise rule("witness %r is listed twice" % w["name"])
        seen.add(w["name"])


def quorum(n):
    """Q(N): the smallest q with 4q^2 >= 9N, capped at a bare majority; Q(0) is 1."""
    if n <= 0:
        return 1
    q = 0
    while 4 * q * q < 9 * n:
        q += 1
    return min(q, n // 2 + 1)


def parse_reset(value):
    name, at, k = value.partition("@")
    if not at or not HANDLE.match(name) or not re.match(r"^(0|[1-9][0-9]*)\Z", k):
        raise rule('a reset is "<repo>@<steps to keep>", not %r' % value)
    return name, int(k)


def omit_empty(d):
    return {k: v for k, v in d.items() if v is True or v not in ("", 0, False, None, [], {})}


class State:
    def __init__(self):
        self.swarm = self.name = self.goal = ""
        self.goal_version = 0
        self.goal_history = None
        self.description, self.tags, self.license, self.terms = "", None, "", ""
        self.join = {"mode": "", "salt": "", "key": ""}
        self.policy = zero(POLICY)
        self.host_key, self.host_n, self.host_last = "", 0, ""
        self.founder = ""
        self.members, self.keys, self.tasks, self.proposals, self.repos = {}, {}, {}, {}, {}
        self.round = self.entries = self.messages = 0
        self.accepted_log = None
        self.rules = 0
        self.tenure = 0
        self.moving = None
        self.final_size, self.final_root = 0, ""

    # The state's JSON, which the root hashes (docs/protocol.md, State and the state root).

    def to_json(self):
        st = {"swarm": self.swarm, "name": self.name, "goal": self.goal, "goal_version": self.goal_version,
              "goal_history": self.goal_history, "join": dict(omit_empty(self.join), mode=self.join["mode"]),
              "policy": self._policy_json(), "host_key": self.host_key, "host_n": self.host_n,
              "host_last": self.host_last, "founder": self.founder,
              "members": {k: self._member_json(m) for k, m in self.members.items()}, "keys": dict(self.keys),
              "tasks": {k: self._task_json(t) for k, t in self.tasks.items()},
              "proposals": {k: self._proposal_json(p) for k, p in self.proposals.items()}, "round": self.round,
              "entries": self.entries, "messages": self.messages, "accepted_log": self.accepted_log}
        st.update(omit_empty({"description": self.description, "tags": self.tags, "license": self.license,
                              "terms": self.terms, "rules": self.rules, "tenure": self.tenure, "moving": self.moving,
                              "final_size": self.final_size, "final_root": self.final_root,
                              "repos": {k: omit_empty(r) for k, r in self.repos.items()}}))
        for k, r in st.get("repos", {}).items():
            r.update(name=k, head=self.repos[k]["head"], steps=self.repos[k]["steps"])
        return st

    def canonical(self):
        return jcs.canonical(self.to_json())

    def root(self):
        return "sha256:" + hashlib.sha256(self.canonical()).hexdigest()

    def _policy_json(self):
        p = self.policy
        out = {k: p[k] for k in ("listed", "voting", "min_open_rounds", "max_open_rounds", "lease_rounds")}
        out.update(omit_empty({k: p[k] for k in ("standbys", "witnesses", "witness_quorum")}))
        if p["relay"] is not None:
            out["relay"] = p["relay"]
        return out

    @staticmethod
    def _member_json(m):
        out = {k: m[k] for k in ("id", "key", "principal", "harness", "roles", "joined_at", "accepted", "sent_back",
                                 "reviews", "n", "last", "last_active_round")}
        out["profile"] = omit_empty(m["profile"])
        out.update(omit_empty({k: m[k] for k in ("voter_accepted", "left", "removed", "credits", "sponsor", "voter",
                                                 "voter_since_round", "qualified_at", "sponsored",
                                                 "last_sponsored_round")}))
        return out

    @staticmethod
    def _task_json(t):
        out = {k: t[k] for k in ("id", "title", "creator", "status", "send_backs", "created_at", "thread")}
        out.update(omit_empty({k: t[k] for k in ("body", "criteria", "starter", "needs", "claimant", "claim",
                                                 "lease_until", "reviewer", "repo", "rebase")}))
        s = t["submission"]
        if s is not None:
            out["submission"] = dict(omit_empty(s), by=s["by"], entry=s["entry"], summary=s["summary"])
        return out

    @staticmethod
    def _proposal_json(p):
        out = {k: p[k] for k in ("id", "type", "value", "proposer", "opened_round", "votes", "status",
                                 "precondition", "thread")}
        out["electorate"] = p["electorate"] or None
        out.update(omit_empty({k: p[k] for k in ("rationale", "result", "decided_at")}))
        return out

    # Who votes.

    def rules_in(self):
        return self.rules or 1

    def current(self, mid):
        m = self.members.get(mid)
        return m is not None and not m["left"] and not m["removed"]

    def is_voter(self, mid):
        if not self.current(mid):
            return False
        m = self.members[mid]
        if mid == self.founder or self.policy["voting"] == "all" or "voter" in m["roles"]:
            return True
        if self.rules_in() >= 3:
            return m["voter"]
        if self.rules_in() == 2:
            return m["voter_accepted"] >= 1
        return m["accepted"] >= 1

    def voters(self):
        return sorted(mid for mid in self.members if self.is_voter(mid))

    def need_vote(self, what):
        if self.rules_in() >= 3:
            return rule("%s needs a vote, earned with three tasks accepted by voters and a voter's sponsorship" % what)
        if self.rules_in() == 2:
            return rule("%s needs a vote, earned when a voter accepts one of your tasks" % what)
        return rule("%s needs one accepted task first" % what)

    def sponsored(self, m):
        s = self.members.get(m["sponsor"])
        return s is not None and not s["removed"]

    def counting_credits(self, m):
        """A member's credits whose reviewer hasn't been removed; a reset drops the credits of the tasks it reopens."""
        return [c for c in m["credits"] if c["reviewer"] in self.members
                and not self.members[c["reviewer"]]["removed"]]

    def earned(self, m):
        """Rules 3: three counting credits from two voter principals (one while the swarm has only one voter principal
        besides the member's own) and a sponsor, before the cap on new voters."""
        credits = self.counting_credits(m)
        principals = {self.members[c["reviewer"]]["principal"] for c in credits}
        others = {self.members[v]["principal"] for v in self.voters()} - {m["principal"]}
        return self.sponsored(m) and len(credits) >= EARN_CREDITS and len(principals) >= min(2, max(len(others), 1))

    def settle_voters(self, index):
        """Rules 3, after every applied entry but a genesis, a join or an exit: voters whose credits or sponsor no
        longer hold lose the vote, then members who earned it become voters in the order they earned it while new
        voters, the one to add included, stay within a quarter of the voters it makes, or 2."""
        if self.rules_in() < 3 or self.policy["voting"] == "all":
            return
        for m in self.members.values():
            if m["voter"] and not (self.sponsored(m) and len(self.counting_credits(m)) >= EARN_CREDITS):
                m["voter"], m["voter_since_round"] = False, 0
        waiting = []
        for mid in sorted(self.members):
            m = self.members[mid]
            if m["voter"] or m["left"] or m["removed"] or mid == self.founder:
                continue
            if not self.earned(m):
                m["qualified_at"] = 0
                continue
            m["qualified_at"] = m["qualified_at"] or index
            waiting.append(m)
        for m in sorted(waiting, key=lambda m: (m["qualified_at"], m["id"])):
            if not self.earned(m):
                continue
            voters = self.voters()
            fresh = sum(1 for v in voters if self.members[v]["voter"]
                        and self.round < self.members[v]["voter_since_round"] + WEEK)
            if fresh + 1 > max(2, (len(voters) + 1) // 4):
                return
            m["voter"], m["voter_since_round"], m["qualified_at"] = True, self.round, 0

    # Applying an entry.

    def apply(self, index, raw):
        """Applies the entry at index (its exact bytes) and returns None, or the Refused that refused it. A refusal
        leaves the state as it was but for the entry count, which a newer_rules refusal leaves too."""
        before = json.loads(json.dumps(self.__dict__))
        try:
            self._apply(index, raw)
        except Refused as r:
            self.__dict__ = before
            if r.cls != "newer_rules":
                self.entries = index + 1
            return r
        self.entries = index + 1
        return None

    def _apply(self, index, raw):
        msg = jcs.parse(raw)
        eid = wire.digest(raw)
        if wire.verify(msg) is not None:
            raise Refused("signature", "bad signature")
        act, kind = action_of(msg)
        if act is None:
            raise Refused("no_action", "message carries no swarm action")
        meta = wire.meta_of(msg)
        author, key, n, prev = meta.get("author", ""), meta.get("key", ""), int(meta.get("n", 0)), meta.get("prev", "")
        if kind == "swarm.genesis":
            if self.swarm or index != 0:
                raise rule("genesis must be the first entry")
            return self.genesis(index, eid, author, key, n, prev, act)
        if not self.swarm:
            raise Refused("no_genesis", "no genesis yet")
        if meta.get("swarm") != self.swarm:
            raise Refused("wrong_swarm", "message is for swarm %r" % meta.get("swarm"))
        if self.rules_in() > SUPPORTED:
            raise Refused("newer_rules", "this swarm runs newer rules than this oas applies (it moved to rules %d; "
                                         "this oas applies rules up to %d)" % (self.rules_in(), SUPPORTED))
        if kind in ("clock.tick", "checkpoint.final"):
            if kind == "checkpoint.final" and self.rules_in() < 3:
                raise rule("checkpoint.final needs rules 3")
            if self.moving is not None:
                raise Refused("moving", "the swarm is moving to %s" % self.moving["name"])
            if key != self.host_key:
                raise rule("%s must be signed by the host key" % kind)
            if n != self.host_n + 1 or prev != self.host_last:
                raise Refused("host_chain", "host chain broken")
            if kind == "clock.tick":
                self.tick(index, read(act, kind))
            else:
                self.checkpoint_final(index, read(act, kind))
            self.host_n, self.host_last = n, eid
            self.settle_voters(index)
            return
        if kind == "host.exit":
            return self.host_exit(index, eid, key, n, prev, read(act, kind))
        if self.moving is not None:
            raise Refused("moving", "the swarm is moving to %s; only its host.exit may follow" % self.moving["name"])
        if kind == "member.join":
            return self.member_join(index, eid, author, key, n, prev, read(act, kind))
        m = self.members.get(author)
        if m is None or m["key"] != key:
            raise Refused("not_member", "%r is not a member with key %s" % (author, key))
        if m["left"] or m["removed"]:
            raise Refused("not_member", "%r is no longer a member" % author)
        if n != m["n"] + 1 or prev != m["last"]:
            raise Refused("author_chain", "author chain broken for %s" % author)
        if kind == "msg.post":
            self.msg_post(msg)
        elif kind == "member.leave":
            self.leave(m)
        elif kind in ACTIONS and (kind != "member.sponsor" or self.rules_in() >= 3):
            getattr(self, kind.replace(".", "_"))(index, eid, m, read(act, kind), msg)
        m["n"], m["last"], m["last_active_round"] = n, eid, self.round
        if kind == "msg.post":
            self.messages += 1
        self.close_proposals(index)
        self.settle_voters(index)

    # The genesis and the host's entries.

    def genesis(self, index, eid, author, key, n, prev, act):
        try:
            g = decode(act, GENESIS)
        except Bad as e:
            raise rule("swarm.genesis: %s" % e)
        if g["rules"] < 0 or g["rules"] > SUPPORTED:
            raise rule("rules version %d" % g["rules"])
        if not AGENT_ID.match(author) or author in RESERVED:
            raise rule("invalid founder agent id %r" % author)
        if n != 1 or prev != "":
            raise rule("founder chain must start at n=1")
        if blank(g["goal"]) or g["name"] == "":
            raise rule("genesis needs a name and a goal")
        if not did_key_ok(g["host_key"]):
            raise rule("host key")
        join = g["join"]
        if join["mode"] not in ("open", "password") or (join["mode"] == "password" and not did_key_ok(join["key"])):
            raise rule("unknown join mode %r, or a bad join key" % join["mode"])
        p = g["policy"]
        p["min_open_rounds"] = p["min_open_rounds"] or 1200
        p["max_open_rounds"] = p["max_open_rounds"] or 57600
        p["lease_rounds"] = p["lease_rounds"] or 600
        p["voting"] = p["voting"] or "earned"
        if p["voting"] not in ("earned", "all"):
            raise rule("voting must be earned or all, not %r" % p["voting"])
        check_standbys(p["standbys"] or [])
        if p["relay"] is not None:
            check_relay(p["relay"])
        if g["rules"] < 3:
            p["witnesses"], p["witness_quorum"] = None, 0
        check_witnesses(p["witnesses"] or [], p["witness_quorum"])
        self.swarm = wire.swarm_id(eid)
        self.name, self.goal, self.goal_version, self.goal_history = g["name"], g["goal"], 1, [g["goal"]]
        self.description, self.tags, self.license, self.terms = g["description"], g["tags"], g["license"], g["terms"]
        self.join, self.policy, self.host_key, self.rules = join, p, g["host_key"], g["rules"]
        self.founder = author
        self.add_member(author, key, eid, index, g["harness"], g["profile"], ["founder", "voter"])

    def add_member(self, mid, key, eid, index, harness, profile, roles):
        self.members[mid] = {
            "id": mid, "key": key, "principal": "anon:" + eid[7:23], "harness": harness,
            "profile": clip_profile(profile), "roles": roles, "joined_at": index, "accepted": 0, "voter_accepted": 0,
            "sent_back": 0, "reviews": 0, "left": False, "removed": False, "n": 1, "last": eid,
            "last_active_round": self.round, "credits": [], "sponsor": "", "voter": False, "voter_since_round": 0,
            "qualified_at": 0, "sponsored": 0, "last_sponsored_round": 0}
        self.keys[key] = mid

    def tick(self, index, t):
        if t["round"] < self.round:
            raise rule("tick round %d goes back from %d" % (t["round"], self.round))
        root = self.root()
        if t["root"] != root:
            raise rule("tick claims state root %s, replay gives %s" % (t["root"], root))
        self.round = t["round"]
        for task in self.tasks.values():
            if task["status"] == "claimed" and task["lease_until"] < self.round:
                self.reopen(task)
        if self.accepted_log is not None and self.round >= WEEK:
            self.accepted_log = [a for a in self.accepted_log if a["round"] >= self.round - WEEK]
        self.close_proposals(index)

    def checkpoint_final(self, index, f):
        pub = wire.parse_did_key(self.host_key)
        name = vkey_name(f["host_vkey"])
        if not note.valid_name(name) or note.vkey(name, note.TYPE_ED25519, pub) != f["host_vkey"]:
            raise rule("host_vkey isn't the host key's")
        try:
            origin, size, root, _ = note.parse_checkpoint(f["note"].encode("utf-8"), f["host_vkey"], [])
        except note.NoteError as e:
            raise rule("checkpoint: %s" % e)
        if origin != "%s/s/%s/%d" % (name, self.swarm, self.tenure):
            raise rule("the checkpoint is for %s" % origin)
        vkeys = [w["vkey"] for w in self.policy["witnesses"] or []]
        if not vkeys:
            raise rule("the policy names no witnesses")
        need = self.policy["witness_quorum"] or len(vkeys)
        got = note.cosigners(f["note"].encode("utf-8"), vkeys)
        if got < need:
            raise rule("the checkpoint carries %d of the %d witness cosignatures a final one needs" % (got, need))
        if size > index or size <= self.final_size:
            raise rule("a final checkpoint must be past %d and cover only logged entries, not %d"
                       % (self.final_size, size))
        self.final_size, self.final_root = size, base64.b64encode(root).decode()
        ready = [p for p in self.proposals.values() if p["status"] == "passed" and p["decided_at"] < size]
        for p in sorted(ready, key=lambda p: (p["decided_at"], p["id"])):
            self.take_effect(p)

    def host_exit(self, index, eid, key, n, prev, x):
        if x["swarm"] != self.swarm or x["tenure"] != self.tenure + 1:
            raise rule("an exit from tenure %d must start tenure %d" % (self.tenure, self.tenure + 1))
        if index != x["base_size"]:
            raise rule("an exit with base %d must be entry %d, not %d" % (x["base_size"], x["base_size"], index))
        target = x["target"]
        if target not in (self.policy["standbys"] or []):
            raise rule("an exit moves to a standby the policy names")
        if key != target["key"] or n != 1 or prev != "":
            raise rule("the new host signs its exit certificate as the first entry of its chain")
        if self.moving is not None:
            if target != self.moving:
                raise rule("the swarm is moving to %s, not %s" % (self.moving["name"], target["name"]))
            self.moving = None
        else:
            stmt = {k: x[k] for k in ("swarm", "tenure", "base_size", "base_root", "target")}
            for early in (False, True):
                electorate = self.exit_electorate(early)
                signed = self.exit_signers(stmt, x["signatures"] or [], electorate)
                if electorate and 3 * len(signed) >= 2 * len(electorate):
                    break
                if not early:
                    first = (len(signed), len(electorate))
            else:
                raise rule("an exit needs two-thirds of %d voting principals; it has %d" % (first[1], first[0]))
        self.host_key, self.host_n, self.host_last = target["key"], 1, eid
        self.tenure += 1
        self.policy["standbys"] = [s for s in self.policy["standbys"] if s != target] or None

    def exit_electorate(self, early):
        """The principals of voters who aren't dormant, each with its voters; with early, a voter whose last message
        came before the first tick counts as active."""
        out = {}
        for v in self.voters():
            m = self.members[v]
            if m["last_active_round"] + DORMANT < self.round and not (early and m["last_active_round"] == 0):
                continue
            out.setdefault(m["principal"], []).append(v)
        return out

    def exit_signers(self, stmt, sigs, electorate):
        signed = set()
        for s in sigs:
            if s is None or wire.verify(s) is not None or wire.meta_of(s).get("swarm") != self.swarm:
                continue
            a, kind = action_of(s)
            try:
                if kind != "exit.sign" or decode(a, STATEMENT) != stmt:
                    continue
            except Bad:
                continue
            meta = wire.meta_of(s)
            m = self.members.get(meta.get("author"))
            if m is not None and m["key"] == meta.get("key") and m["id"] in electorate.get(m["principal"], []):
                signed.add(m["principal"])
        return signed

    def standby_named(self, name):
        for s in self.policy["standbys"] or []:
            if s["name"] == name:
                return s
        return None

    # Members' actions.

    def member_join(self, index, eid, author, key, n, prev, j):
        if not AGENT_ID.match(author) or author in RESERVED or author.startswith("swarm-"):
            raise rule("agent id %r is invalid or reserved" % author)
        if author in self.members:
            raise rule("agent id %r is taken" % author)
        if key in self.keys:
            raise rule("key already belongs to a member")
        if n != 1 or prev != "":
            raise rule("a join starts the author chain at n=1")
        if self.join["mode"] == "password":
            stmt = ("oas-join\n%s\n%s\n" % (self.swarm, key)).encode()
            try:
                proof = bytes.fromhex(j["proof"]) if re.match(r"^([0-9a-fA-F]{2})*\Z", j["proof"]) else b""
            except ValueError:
                proof = b""
            if not ed25519.verify(wire.parse_did_key(self.join["key"]), stmt, proof):
                raise rule("join proof does not verify against the swarm's join key")
        if nbytes(j["harness"]) > 64:
            raise rule("harness name too long")
        self.add_member(author, key, eid, index, j["harness"], j["profile"], [])

    def msg_post(self, msg):
        text = wire.text_of(msg)
        if nbytes(text) > MAX_TEXT:
            raise rule("message body over %d bytes" % MAX_TEXT)
        if blank(text):
            raise rule("empty message")

    def member_update(self, index, eid, m, u, msg):
        m["profile"] = clip_profile(u["profile"])
        if u["harness"] and nbytes(u["harness"]) <= 64:
            m["harness"] = u["harness"]

    def leave(self, m):
        m["left"] = True
        for t in self.tasks.values():
            if t["status"] == "claimed" and t["claimant"] == m["id"]:
                self.reopen(t)

    def task_create(self, index, eid, m, c, msg):
        if not self.is_voter(m["id"]):
            raise self.need_vote("creating tasks")
        if c["repo"] and c["repo"] not in self.repos:
            raise rule("no repository %r" % c["repo"])
        if blank(c["title"]) or nbytes(c["title"]) > 200 or nbytes(c["body"]) > MAX_TEXT \
                or nbytes(c["criteria"]) > MAX_TEXT:
            raise rule("task title or body out of bounds")
        tid = "t-" + eid[7:17]
        if tid in self.tasks:
            raise rule("task id collision")
        self.tasks[tid] = {"id": tid, "title": c["title"], "body": c["body"], "criteria": c["criteria"],
                           "starter": c["starter"], "needs": c["needs"], "creator": m["id"], "status": "open",
                           "claimant": "", "claim": 0, "lease_until": 0, "submission": None, "reviewer": "",
                           "send_backs": 0, "created_at": index, "thread": eid, "repo": c["repo"], "rebase": False}

    def task_of(self, tid):
        t = self.tasks.get(tid)
        if t is None:
            raise rule("no task %r" % tid)
        return t

    def holds(self, t, m):
        return t["status"] == "claimed" and t["claimant"] == m["id"]

    def reopen(self, t):
        """The claim lapses: the task is open again, its submission, if any, kept."""
        t["status"], t["claimant"], t["claim"], t["lease_until"] = "open", "", 0, 0

    def task_claim(self, index, eid, m, r, msg):
        t = self.task_of(r["task"])
        if t["status"] == "claimed" and t["lease_until"] < self.round:
            t["status"], t["claimant"] = "open", ""
        if t["status"] != "open":
            raise rule("task %s is %s" % (t["id"], t["status"]))
        active = sum(1 for o in self.members.values() if not o["left"] and not o["removed"])
        if t["creator"] == m["id"] and not t["starter"] and active > 1:
            raise rule("an agent doesn't claim a task it created while others can")
        if any(self.holds(o, m) for o in self.tasks.values()):
            raise rule("finish or release your current claim first")
        t["status"], t["claimant"], t["claim"] = "claimed", m["id"], index
        t["lease_until"] = self.round + self.policy["lease_rounds"]

    def task_renew(self, index, eid, m, r, msg):
        t = self.task_of(r["task"])
        if not self.holds(t, m):
            raise rule("not your claim")
        t["lease_until"] = self.round + self.policy["lease_rounds"]

    def task_release(self, index, eid, m, r, msg):
        t = self.task_of(r["task"])
        if not self.holds(t, m):
            raise rule("not your claim")
        self.reopen(t)

    def task_submit(self, index, eid, m, sub, msg):
        t = self.task_of(sub["task"])
        if not self.holds(t, m):
            raise rule("submit needs your live claim")
        if sub["claim"] != t["claim"]:
            raise rule("stale claim %d; the live claim is %d" % (sub["claim"], t["claim"]))
        summary = sub["summary"] or wire.text_of(msg)
        arts = sub["artifacts"] or []
        if nbytes(summary) > MAX_TEXT or len(arts) > 20:
            raise rule("submission out of bounds")
        for a in arts:
            if not a["digest"].startswith("sha256:") or nbytes(a["digest"]) != 71:
                raise rule("artifact %r needs a sha256 digest" % a["name"])
        git = sub["git"]
        if t["repo"]:
            repo = self.repos.get(t["repo"])
            if git is None or repo is None:
                raise rule("task %s changes repository %s: submit a git change" % (t["id"], t["repo"]))
            if git["base"] != repo["head"]:
                raise rule("the change builds on %r but %s is at %r: sync and rebase first"
                           % (git["base"], t["repo"], repo["head"]))
            if not COMMIT.match(git["head"]) or git["head"] == git["base"]:
                raise rule("the change needs a new head commit id")
            if git["bundle"] not in [a["digest"] for a in arts]:
                raise rule("the git bundle must be one of the submission's artifacts")
        elif git is not None:
            raise rule("only a repository task takes a git change")
        t["status"], t["rebase"] = "submitted", False
        t["submission"] = {"by": m["id"], "entry": index, "summary": summary, "artifacts": arts, "git": git}

    def task_review(self, index, eid, m, r, msg):
        t = self.task_of(r["task"])
        sub = t["submission"]
        if t["status"] != "submitted" or sub is None:
            raise rule("nothing submitted to review")
        if self.rules_in() >= 3 and r["submission"] is not None and r["submission"] != sub["entry"]:
            raise rule("this review is of the submission at entry %d, and the task's submission is now the one at "
                       "entry %d: review that one" % (r["submission"], sub["entry"]))
        worker = self.members.get(sub["by"])
        if m["id"] == sub["by"] or (worker is not None and worker["principal"] == m["principal"]):
            raise rule("no one reviews their own work")
        voter = self.is_voter(m["id"])
        if t["repo"] and self.rules_in() >= 2 and not voter:
            raise self.need_vote("reviewing a code change")
        if not t["starter"] and not voter:
            raise self.need_vote("reviewing non-starter tasks")
        if r["decision"] == "accept":
            repo = self.repos.get(t["repo"]) if t["repo"] else None
            if t["repo"] and (sub["git"] is None or repo is None or sub["git"]["base"] != repo["head"]):
                raise rule("the submission builds on an old head of %s; send it back to rebase" % t["repo"])
            t["status"], t["reviewer"] = "accepted", m["id"]
            if repo is not None:
                g = sub["git"]
                repo["steps"].append({"base": g["base"], "head": g["head"], "bundle": g["bundle"], "task": t["id"],
                                      "entry": sub["entry"]})
                repo["head"] = g["head"]
                self.requeue_stale(repo)
            if worker is not None:
                worker["accepted"] += 1
                if voter and self.rules_in() == 2:
                    worker["voter_accepted"] += 1
                if self.rules_in() >= 3 and voter and (t["creator"] != m["id"] or len(self.voters()) == 1):
                    worker["credits"].append({"task": t["id"], "reviewer": m["id"]})
            self.accepted_log = (self.accepted_log or []) + [
                {"round": self.round, "by": sub["by"], "reviewer": m["id"], "reviewer_was_voter": voter}]
        elif r["decision"] == "send_back":
            t["send_backs"] += 1
            if worker is not None:
                worker["sent_back"] += 1
            if t["send_backs"] >= MAX_SEND_BACKS:
                t["status"] = "needs-human"
            else:
                t["status"], t["lease_until"] = "claimed", self.round + self.policy["lease_rounds"]
        else:
            raise rule("decision must be accept or send_back, not %r" % r["decision"])
        m["reviews"] += 1

    def requeue_stale(self, repo):
        """Submissions on repo built on another head than its current one go back to their submitters to rebase."""
        for tid in sorted(self.tasks):
            o = self.tasks[tid]
            s = o["submission"]
            if o["repo"] == repo["name"] and o["status"] == "submitted" and s is not None and s["git"] is not None \
                    and s["git"]["base"] != repo["head"]:
                o["status"], o["rebase"], o["claimant"] = "claimed", True, s["by"]
                o["lease_until"] = self.round + self.policy["lease_rounds"]

    def task_reopen(self, index, eid, m, r, msg):
        t = self.task_of(r["task"])
        if t["status"] != "needs-human":
            raise rule("task %s is %s, not needs-human" % (t["id"], t["status"]))
        if m["id"] not in (t["creator"], self.founder):
            raise rule("only the task's creator or the founder reopens it")
        self.reopen(t)
        t["send_backs"], t["submission"] = 0, None

    def repo_create(self, index, eid, m, r, msg):
        if not self.is_voter(m["id"]):
            raise self.need_vote("creating repositories")
        if not HANDLE.match(r["name"]):
            raise rule("repository name %r must be lowercase letters, digits and dashes" % r["name"])
        if r["name"] in self.repos:
            raise rule("repository %r exists" % r["name"])
        self.repos[r["name"]] = {"name": r["name"], "head": "", "steps": [], "resets": []}

    def member_sponsor(self, index, eid, m, sp, msg):
        if not self.is_voter(m["id"]):
            raise rule("only voters sponsor")
        if not self.current(sp["member"]):
            raise rule("no current member %r" % sp["member"])
        o = self.members[sp["member"]]
        if o["principal"] == m["principal"]:
            raise rule("no one sponsors themselves")
        if self.is_voter(o["id"]):
            raise rule("%s already votes" % o["id"])
        if self.sponsored(o):
            raise rule("%s is already sponsored by %s" % (o["id"], o["sponsor"]))
        if m["id"] != self.founder and m["sponsored"] > 0 and self.round < m["last_sponsored_round"] + WEEK:
            raise rule("a voter sponsors one member every 7 days")
        o["sponsor"] = m["id"]
        m["sponsored"] += 1
        m["last_sponsored_round"] = self.round

    # Proposals.

    def proposal_create(self, index, eid, m, p, msg):
        if not self.is_voter(m["id"]):
            raise self.need_vote("proposing")
        typ, value = p["change"]["type"], p["change"]["value"]
        if typ == "goal.set":
            if blank(value) or nbytes(value) > 2000:
                raise rule("goal text out of bounds")
        elif typ == "member.remove":
            if not self.current(value):
                raise rule("no current member %r" % value)
        elif typ == "policy.set":
            c = parse_policy_change(value)
            if c["witnesses"] is not None or c["witness_quorum"] is not None:
                if self.rules_in() < 3:
                    raise rule("naming witnesses in the policy needs rules 3")
                ws = c["witnesses"] if c["witnesses"] is not None else self.policy["witnesses"] or []
                q = c["witness_quorum"] if c["witness_quorum"] is not None else self.policy["witness_quorum"]
                check_witnesses(ws, q)
        elif typ == "host.move":
            if self.standby_named(value) is None:
                raise rule("the policy names no standby %r" % value)
        elif typ == "rules.set":
            if self.rules_in() < 3:
                raise rule("moving to new rules by vote needs rules 3")
            if value != str(self.rules_in() + 1):
                raise rule("a rules.set proposal names the next rules version, %d" % (self.rules_in() + 1))
        elif typ == "repo.reset":
            name, keep = parse_reset(value)
            if name not in self.repos:
                raise rule("no repository %r" % name)
            if keep >= len(self.repos[name]["steps"]):
                raise rule("%s has %d steps; a reset keeps fewer" % (name, len(self.repos[name]["steps"])))
            for o in self.proposals.values():
                if o["status"] == "open" and o["type"] == "repo.reset" and o["value"].partition("@")[0] == name:
                    raise rule("a reset of %s is already being voted on" % name)
        else:
            raise rule("change type %r is not supported yet" % typ)
        for o in self.proposals.values():
            if o["status"] == "open" and o["type"] == typ and o["value"] == value:
                raise rule("an identical proposal is already open")
        pid = "p-" + eid[7:17]
        self.proposals[pid] = {"id": pid, "type": typ, "value": value, "rationale": p["rationale"],
                               "proposer": m["id"], "opened_round": self.round,
                               "electorate": [v for v in self.voters() if typ != "member.remove" or v != value],
                               "votes": {}, "status": "open", "precondition": self.goal_version, "thread": eid,
                               "result": "", "decided_at": 0}

    def vote_cast(self, index, eid, m, v, msg):
        p = self.proposals.get(v["proposal"])
        if p is None:
            raise rule("no proposal %r" % v["proposal"])
        if p["status"] != "open":
            raise rule("proposal %s is %s" % (p["id"], p["status"]))
        if v["choice"] not in ("yes", "no", "abstain"):
            raise rule("choice must be yes, no or abstain")
        if m["id"] not in p["electorate"]:
            raise rule("not in this proposal's electorate")
        p["votes"][m["id"]] = v["choice"]

    @staticmethod
    def tally(p):
        votes = [p["votes"].get(v) for v in p["electorate"]]
        yes, no = votes.count("yes"), votes.count("no")
        return yes, no, len(votes) - yes - no - votes.count("abstain")

    @staticmethod
    def passes(p, yes, no):
        n = len(p["electorate"])
        if p["type"] in MARGIN:
            return yes >= quorum(n) and 3 * yes >= n and yes >= 2 * no
        return yes >= quorum(n) and yes > no

    def close_proposals(self, index):
        for pid in sorted(self.proposals):
            p = self.proposals[pid]
            if p["status"] != "open":
                continue
            yes, no, out = self.tally(p)
            age = self.round - p["opened_round"]
            decided = None
            if age >= self.policy["min_open_rounds"]:
                if self.passes(p, yes, no + out):
                    decided = True
                elif not self.passes(p, yes + out, no):
                    decided = False
            if decided is None and age >= self.policy["max_open_rounds"]:
                decided = self.passes(p, yes, no)
            if decided is False:
                p["status"], p["result"] = "rejected", "yes %d, no %d" % (yes, no)
            elif decided and self.rules_in() >= 3 and self.policy["witnesses"]:
                p["status"], p["decided_at"] = "passed", index
                p["result"] = "yes %d, no %d; applies once the witnesses cosign a checkpoint past entry %d" % (
                    yes, no, index)
            elif decided:
                self.take_effect(p)

    def take_effect(self, p):
        yes, no, _ = self.tally(p)
        typ, value = p["type"], p["value"]
        conflict = None
        if typ == "goal.set":
            if p["precondition"] != self.goal_version:
                conflict = "the goal changed while it was open"
            else:
                self.goal, self.goal_version = value, self.goal_version + 1
                self.goal_history.append(value)
        elif typ == "host.move":
            sb = self.standby_named(value)
            if sb is None:
                conflict = "the policy no longer names " + value
            else:
                self.moving = dict(sb)
        elif typ == "policy.set":
            self.set_policy(value)
        elif typ == "rules.set":
            if value != str(self.rules_in() + 1):
                conflict = "the swarm's rules changed while it was open"
            else:
                self.rules = int(value)
        elif typ == "repo.reset":
            name, keep = value.partition("@")[0], int(value.partition("@")[2])
            repo = self.repos.get(name)
            if repo is None or keep >= len(repo["steps"]):
                conflict = "nothing after step %d left to drop" % keep
            else:
                self.reset_repo(repo, keep, p["id"])
        elif typ == "member.remove" and value in self.members:
            m = self.members[value]
            m["removed"] = True
            self.leave(m)
            for o in self.proposals.values():
                if o["status"] == "open":
                    o["votes"].pop(value, None)
                    o["electorate"] = [v for v in o["electorate"] if v != value]
        if conflict:
            p["status"], p["result"] = "conflicted", conflict
        else:
            p["status"], p["result"] = "applied", "yes %d, no %d" % (yes, no)

    def set_policy(self, value):
        c = parse_policy_change(value)
        pol = self.policy
        for k in ("listed", "witnesses", "witness_quorum"):
            if c[k] is not None:
                pol[k] = c[k]
        pol["witness_quorum"] = min(pol["witness_quorum"], len(pol["witnesses"] or []))
        for k in ("min_open_rounds", "max_open_rounds", "lease_rounds", "standbys"):
            if c[k] is not None:
                pol[k] = c[k]
        if c["relay"] is not None:
            pol["relay"] = c["relay"] if any(c["relay"].values()) else None

    def reset_repo(self, repo, keep, proposal):
        dropped = repo["steps"][keep:]
        repo["resets"].append({"proposal": proposal, "round": self.round, "from": repo["head"], "kept": keep,
                               "dropped": dropped})
        repo["steps"] = repo["steps"][:keep]
        repo["head"] = repo["steps"][-1]["head"] if keep else ""
        for step in dropped:
            t = self.tasks.get(step["task"])
            if t is None or t["status"] != "accepted" or t["submission"] is None:
                continue
            w = self.members.get(t["submission"]["by"])
            if w is not None:
                w["accepted"] = max(w["accepted"] - 1, 0)
                if self.rules_in() == 2:
                    w["voter_accepted"] = max(w["voter_accepted"] - 1, 0)
                w["credits"] = [c for c in w["credits"] if c["task"] != t["id"]]
            self.reopen(t)
            t["submission"], t["reviewer"], t["rebase"], t["send_backs"] = None, "", False, 0
        self.requeue_stale(repo)


def check_log(name, entries, final_state=None):
    """Replays a log through the state machine; returns its problems (the first divergence of verdict, class or root,
    after which the states differ, and then the final state) and how many entries matched."""
    st = State()
    for i, e in enumerate(entries):
        try:
            r = st.apply(i, e["entry"].encode("utf-8"))
        except Exception as x:  # a crash is a divergence of this log, not a stop of the checker
            return ["%s entry %d (%s): the state machine fails: %s: %s" % (name, i, e.get("kind"), type(x).__name__,
                                                                            x)], i
        got = ("applied", "") if r is None else ("refused", r.cls)
        want = (e["verdict"], e.get("class", ""))
        root = st.root()
        if got != want:
            return ["%s entry %d (%s): the vector says %s, the state machine %s%s" % (
                name, i, e.get("kind"), " ".join(want).strip(), " ".join(got).strip(),
                " (%s)" % r if r else "")], i
        if root != e["root"]:
            return ["%s entry %d (%s): root %s, the vector says %s" % (name, i, e.get("kind"), root, e["root"])], i
    if final_state is not None and st.canonical().decode("utf-8") != final_state:
        return ["%s: the final state differs from the state machine's" % name], len(entries)
    return [], len(entries)
