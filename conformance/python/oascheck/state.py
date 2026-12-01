"""The state machine of rules 1 to 3 (docs/protocol.md, The state machine and Governance), written from the spec: each
entry's verdict, the class of check that refused it, and the state whose JCS form hashes to the root."""

import base64
import hashlib
import json
import re

from . import ed25519, jcs, note, wire

SUPPORTED = 3
WEEK = 201600
DORMANT = 403200
MAX_TEXT = 8192
STATUSES = ("open", "claimed", "submitted", "accepted", "needs-human")

AGENT_ID = re.compile(r"^[a-z][a-z0-9-]{1,31}$")
REPO_NAME = re.compile(r"^[a-z0-9-]{2,41}$")
HEX_COMMIT = re.compile(r"^([0-9a-f]{40}|[0-9a-f]{64})$")
SPACE = set("\t\n\v\f\r \x85\xa0     　") | {chr(c) for c in range(0x2000, 0x200b)}

SIMPLE = {"goal.set", "repo.reset"}
MARGIN = {"member.remove", "policy.set", "host.move", "rules.set"}


class Refused(Exception):
    def __init__(self, cls, msg):
        Exception.__init__(self, msg)
        self.cls = cls


def rule(msg):
    return Refused("rule", msg)


def blank(s):
    return all(ch in SPACE for ch in s)


def nbytes(s):
    return len(s.encode("utf-8"))


def cut(s, n):
    """s cut to at most n bytes of UTF-8, at a character boundary."""
    b = s.encode("utf-8")
    if len(b) <= n:
        return s
    return b[:n].decode("utf-8", "ignore")


def integer(v, what):
    if isinstance(v, bool) or not isinstance(v, (int, float)) or v != int(v):
        raise rule("%s is not an integer" % what)
    return int(v)


def string(v, what=""):
    if v is None:
        return ""
    if not isinstance(v, str):
        raise rule("%s is not a string" % what)
    return v


def strings(v, what=""):
    if v is None:
        return []
    if not isinstance(v, list) or not all(isinstance(x, str) for x in v):
        raise rule("%s is not a list of strings" % what)
    return list(v)


def obj(v, what=""):
    if v is None:
        return {}
    if not isinstance(v, dict):
        raise rule("%s is not an object" % what)
    return v


def quorum(n):
    if n == 0:
        return 1
    q = 0
    while 4 * q * q < 9 * n:
        q += 1
    return min(q, n // 2 + 1)


def passes(kind, n, yes, no):
    q = quorum(n)
    if kind in SIMPLE:
        return yes >= q and yes > no
    return yes >= q and 3 * yes >= n and yes >= 2 * no


def profile_of(v):
    p = obj(v, "profile")
    return {"description": cut(string(p.get("description")), 500), "model_family": string(p.get("model_family")),
            "model": string(p.get("model")), "skills": strings(p.get("skills"))[:20]}


def omit_empty(d):
    return {k: v for k, v in d.items() if v not in ("", 0, False, None, [], {}) or v is True}


class State:
    def __init__(self):
        self.swarm = ""
        self.name = self.goal = ""
        self.goal_version = 0
        self.goal_history = []
        self.description = self.license = self.terms = ""
        self.tags = []
        self.join = {"mode": ""}
        self.policy = {"listed": False, "voting": "", "min_open_rounds": 0, "max_open_rounds": 0, "lease_rounds": 0,
                       "standbys": [], "relay": {}, "witnesses": [], "witness_quorum": 0}
        self.host_key, self.host_n, self.host_last = "", 0, ""
        self.founder = ""
        self.members, self.keys, self.tasks, self.proposals, self.repos = {}, {}, {}, {}, {}
        self.round = self.entries = self.messages = 0
        self.accepted_log = None
        self.rules = 0
        self.tenure = 0
        self.moving = None
        self.final_size, self.final_root = 0, ""

    # The JSON the root hashes.

    def to_json(self):
        st = {"swarm": self.swarm, "name": self.name, "goal": self.goal, "goal_version": self.goal_version,
              "goal_history": self.goal_history or None, "join": omit_empty(self.join),
              "policy": self._policy_json(), "host_key": self.host_key, "host_n": self.host_n,
              "host_last": self.host_last, "founder": self.founder,
              "members": {k: self._member_json(m) for k, m in self.members.items()}, "keys": dict(self.keys),
              "tasks": {k: self._task_json(t) for k, t in self.tasks.items()},
              "proposals": {k: self._proposal_json(p) for k, p in self.proposals.items()}, "round": self.round,
              "entries": self.entries, "messages": self.messages,
              "accepted_log": None if self.accepted_log is None else [dict(r) for r in self.accepted_log]}
        st["join"]["mode"] = self.join["mode"]
        st.update(omit_empty({"description": self.description, "tags": self.tags, "license": self.license,
                              "terms": self.terms, "rules": self.rules, "tenure": self.tenure,
                              "moving": self.moving, "final_size": self.final_size, "final_root": self.final_root}))
        if self.repos:
            st["repos"] = {k: self._repo_json(r) for k, r in self.repos.items()}
        return st

    def canonical(self):
        return jcs.canonical(self.to_json())

    def root(self):
        return "sha256:" + hashlib.sha256(self.canonical()).hexdigest()

    def _policy_json(self):
        p = self.policy
        out = {k: p[k] for k in ("listed", "voting", "min_open_rounds", "max_open_rounds", "lease_rounds")}
        out.update(omit_empty({k: p[k] for k in ("standbys", "relay", "witnesses", "witness_quorum")}))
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
        if t["submission"] is not None:
            s = t["submission"]
            sub = {"by": s["by"], "entry": s["entry"]}
            sub.update(omit_empty({"summary": s["summary"], "artifacts": s["artifacts"], "git": s["git"]}))
            out["submission"] = sub
        return out

    @staticmethod
    def _proposal_json(p):
        out = {k: p[k] for k in ("id", "type", "value", "proposer", "opened_round", "votes", "status",
                                 "precondition", "thread")}
        out["electorate"] = p["electorate"] or None
        out.update(omit_empty({k: p[k] for k in ("rationale", "result", "decided_at")}))
        return out

    @staticmethod
    def _repo_json(r):
        out = {"name": r["name"], "head": r["head"], "steps": r["steps"]}
        if r["resets"]:
            out["resets"] = r["resets"]
        return out

    # Voters.

    def member_ok(self, mid):
        m = self.members.get(mid)
        return m is not None and not m["left"] and not m["removed"]

    def is_voter(self, mid):
        if not self.member_ok(mid):
            return False
        m = self.members[mid]
        if mid == self.founder or "voter" in m["roles"] or self.policy["voting"] == "all":
            return True
        if self.rules >= 3:
            return m["voter"]
        if self.rules == 2:
            return m["voter_accepted"] >= 1
        return m["accepted"] >= 1

    def voters(self):
        return sorted(mid for mid in self.members if self.is_voter(mid))

    def need_vote(self, what):
        if self.rules >= 3:
            return rule("%s needs a vote, earned with three tasks accepted by voters and a voter's sponsorship" % what)
        if self.rules == 2:
            return rule("%s needs a vote, earned when a voter accepts one of your tasks" % what)
        return rule("%s needs one accepted task first" % what)

    def counting_credits(self, m):
        return [c for c in m["credits"] if not self.members[c["reviewer"]]["removed"]
                and self.tasks.get(c["task"], {}).get("status") == "accepted"]

    def sponsor_ok(self, m):
        s = m["sponsor"]
        return s != "" and s in self.members and not self.members[s]["removed"]

    def qualifies(self, mid):
        m = self.members[mid]
        if not self.member_ok(mid) or not self.sponsor_ok(m):
            return False
        credits = self.counting_credits(m)
        if len(credits) < 3:
            return False
        principals = {self.members[c["reviewer"]]["principal"] for c in credits}
        others = {self.members[v]["principal"] for v in self.voters()} - {m["principal"]}
        return len(principals) >= 2 or (len(principals) >= 1 and len(others) <= 1)

    def settle_voters(self, index):
        """Rules 3: voters whose credits or sponsor no longer hold lose the vote, and members who earned it become
        voters in the order they earned it while the cap allows."""
        if self.rules < 3 or self.policy["voting"] == "all":
            return
        for mid in sorted(self.members):
            m = self.members[mid]
            if m["voter"] and (len(self.counting_credits(m)) < 3 or not self.sponsor_ok(m)):
                m["voter"], m["voter_since_round"] = False, 0
        for mid in sorted(self.members):
            m = self.members[mid]
            if m["voter"] or mid == self.founder:
                continue
            if self.qualifies(mid):
                if not m["qualified_at"]:
                    m["qualified_at"] = index
            else:
                m["qualified_at"] = 0
        waiting = sorted((m["qualified_at"], mid) for mid, m in self.members.items() if m["qualified_at"])
        for _, mid in waiting:
            voters = self.voters()
            new = [v for v in voters if self.members[v]["voter"] and self.round - self.members[v]["voter_since_round"]
                   < WEEK]
            if len(new) >= max(len(voters) // 4, 2):
                break
            m = self.members[mid]
            m["voter"], m["voter_since_round"], m["qualified_at"] = True, self.round, 0

    # Apply.

    def apply(self, index, raw):
        """Applies the entry at index (its exact bytes); returns None, or the Refused that refused it. A refusal leaves
        the state as it was but for the entry count, which newer_rules doesn't advance either."""
        snapshot = self.canonical_copy()
        try:
            self._apply(index, raw)
        except Refused as r:
            self.restore(snapshot)
            if r.cls != "newer_rules":
                self.entries = index + 1
            return r
        self.entries = index + 1
        return None

    def canonical_copy(self):
        return json.loads(json.dumps(self.__dict__))

    def restore(self, snap):
        self.__dict__.clear()
        self.__dict__.update(snap)

    def _apply(self, index, raw):
        msg = jcs.parse(raw)
        eid = wire.digest(raw)
        if wire.verify(msg) is not None:
            raise Refused("signature", "bad signature")
        act = wire.action_of(msg)
        if act is None:
            raise Refused("no_action", "message carries no swarm action")
        meta = wire.meta_of(msg)
        kind = act["oas"]
        author, key = string(meta.get("author")), string(meta.get("key"))
        n, prev = integer(meta.get("n", 0), "n"), string(meta.get("prev"))
        if kind == "swarm.genesis":
            if self.swarm or index != 0:
                raise rule("genesis must be the first entry")
            return self.genesis(eid, author, key, n, prev, act)
        if not self.swarm:
            raise Refused("no_genesis", "no genesis yet")
        if meta.get("swarm") != self.swarm:
            raise Refused("wrong_swarm", "message is for swarm %r" % meta.get("swarm"))
        if self.rules > SUPPORTED:
            raise Refused("newer_rules", "this swarm runs newer rules than this oas applies")
        if kind in ("clock.tick", "checkpoint.final") and (kind == "clock.tick" or self.rules >= 3):
            if self.moving is not None:
                raise Refused("moving", "the swarm is moving to %s" % self.moving["name"])
            if key != self.host_key:
                raise rule("%s must be signed by the host key" % kind)
            if n != self.host_n + 1 or prev != self.host_last:
                raise Refused("host_chain", "host chain broken")
            if kind == "clock.tick":
                self.tick(act)
            else:
                self.checkpoint_final(index, act)
            self.host_n, self.host_last = n, eid
        elif kind == "host.exit":
            self.host_exit(index, eid, key, n, prev, act)
        else:
            if self.moving is not None:
                raise Refused("moving", "the swarm is moving to %s; only its host.exit may follow" % self.moving["name"])
            if kind == "member.join":
                self.member_join(index, eid, author, key, n, prev, act, msg)
                self.settle_voters(index)
                return
            m = self.members.get(author)
            if m is None or m["key"] != key or m["left"] or m["removed"]:
                raise Refused("not_member", "%r is not a member with key %s" % (author, key))
            if n != m["n"] + 1 or prev != m["last"]:
                raise Refused("author_chain", "author chain broken for %s" % author)
            self.member_action(index, eid, m, kind, act, msg)
            m["n"], m["last"], m["last_active_round"] = n, eid, self.round
        self.close_proposals(index)
        self.settle_voters(index)

    # The genesis.

    def _policy(self, p, rules=3):
        p = obj(p, "policy")
        voting = string(p.get("voting")) or "earned"
        if voting not in ("earned", "all"):
            raise rule("voting must be earned or all")
        out = {"listed": bool(p.get("listed")), "voting": voting,
               "min_open_rounds": integer(p.get("min_open_rounds", 0), "min_open_rounds") or 1200,
               "max_open_rounds": integer(p.get("max_open_rounds", 0), "max_open_rounds") or 57600,
               "lease_rounds": integer(p.get("lease_rounds", 0), "lease_rounds") or 600,
               "standbys": self._standbys(p.get("standbys")), "relay": self._relay(p.get("relay")),
               "witnesses": [], "witness_quorum": 0}
        if rules >= 3:
            out["witnesses"] = self._witnesses(p.get("witnesses"))
            out["witness_quorum"] = integer(p.get("witness_quorum", 0), "witness_quorum")
            self._check_quorum(out)
        return out

    @staticmethod
    def _check_quorum(p):
        if p["witness_quorum"] < 0 or p["witness_quorum"] > len(p["witnesses"]):
            raise rule("a witness quorum must be between 1 and the %d witnesses named" % len(p["witnesses"]))

    @staticmethod
    def _standbys(v):
        if v is None:
            return []
        if not isinstance(v, list) or len(v) > 4:
            raise rule("at most 4 standbys")
        out, names, keys = [], set(), set()
        for s in v:
            s = obj(s, "standby")
            sb = {k: string(s.get(k), k) for k in ("name", "url", "key", "vkey")}
            try:
                pub = wire.parse_did_key(sb["key"])
                ver = note.plain_verifier(sb["vkey"])
            except (ValueError, note.NoteError):
                raise rule("standby %r has a bad key" % sb["name"])
            if ver.name != sb["name"] or ver.pub != pub or sb["url"] == "":
                raise rule("standby %r has a bad key" % sb["name"])
            if sb["name"] in names or sb["key"] in keys:
                raise rule("standby %r named twice" % sb["name"])
            names.add(sb["name"])
            keys.add(sb["key"])
            out.append(sb)
        return out

    @staticmethod
    def _relay(v):
        r = obj(v, "relay")
        if not r:
            return {}
        out = {k: string(r.get(k), k) for k in ("name", "url", "vkey")}
        try:
            ver = note.plain_verifier(out["vkey"])
        except note.NoteError:
            raise rule("bad relay key")
        if ver.name != out["name"] or out["url"] == "":
            raise rule("bad relay key")
        return out

    @staticmethod
    def _witnesses(v):
        if v is None:
            return []
        if not isinstance(v, list) or len(v) > 4:
            raise rule("at most 4 witnesses")
        out, names = [], set()
        for w in v:
            w = obj(w, "witness")
            wt = {k: string(w.get(k), k) for k in ("name", "url", "vkey")}
            try:
                ver = note.any_verifier(wt["vkey"])
            except note.NoteError:
                raise rule("bad witness key")
            if ver.name != wt["name"] or wt["name"] in names:
                raise rule("bad witness %r" % wt["name"])
            names.add(wt["name"])
            out.append(wt)
        return out

    def valid_id(self, mid):
        return bool(AGENT_ID.match(mid)) and mid not in RESERVED

    def genesis(self, eid, author, key, n, prev, act):
        if not self.valid_id(author):
            raise rule("agent id %r is invalid or reserved" % author)
        if n != 1 or prev != "":
            raise rule("the genesis starts its author's chain")
        rules = integer(act.get("rules", 0), "rules")
        if rules > SUPPORTED or rules < 0:
            raise rule("rules %d unknown" % rules)
        name, goal = string(act.get("name")), string(act.get("goal"))
        if name == "" or blank(goal):
            raise rule("a genesis needs a name and a goal")
        join = obj(act.get("join"), "join")
        mode = string(join.get("mode"))
        if mode == "password":
            jk = string(join.get("key"))
            try:
                wire.parse_did_key(jk)
            except ValueError:
                raise rule("bad join key")
            self.join = {"mode": mode, "salt": string(join.get("salt")), "key": jk}
        elif mode == "open":
            self.join = {"mode": mode}
        else:
            raise rule("join mode must be open or password")
        host_key = string(act.get("host_key"))
        try:
            wire.parse_did_key(host_key)
        except ValueError:
            raise rule("bad host key")
        harness = string(act.get("harness"))
        if nbytes(harness) > 64:
            raise rule("harness name too long")
        self.policy = self._policy(act.get("policy"), rules or 1)
        self.swarm = wire.swarm_id(eid)
        self.name, self.goal, self.goal_version, self.goal_history = name, goal, 1, [goal]
        self.description, self.license = string(act.get("description")), string(act.get("license"))
        self.tags = strings(act.get("tags"))
        self.host_key, self.rules, self.founder = host_key, rules, author
        self.members[author] = self.new_member(author, key, eid, 0, harness, act.get("profile"), ["founder", "voter"])
        self.keys[key] = author

    def new_member(self, mid, key, eid, index, harness, profile, roles):
        return {"id": mid, "key": key, "principal": "anon:" + eid[7:23], "harness": harness,
                "profile": profile_of(profile), "roles": roles, "joined_at": index, "accepted": 0,
                "voter_accepted": 0, "sent_back": 0, "reviews": 0, "left": False, "removed": False, "n": 1,
                "last": eid, "last_active_round": self.round, "credits": [], "sponsor": "", "voter": False,
                "voter_since_round": 0, "qualified_at": 0, "sponsored": 0, "last_sponsored_round": 0}

    # The host's entries.

    def tick(self, act):
        r = integer(act.get("round", 0), "round")
        if r < self.round:
            raise rule("tick round %d goes back from %d" % (r, self.round))
        want = self.root()
        if act.get("root") != want:
            raise rule("tick claims state root %s, replay gives %s" % (act.get("root"), want))
        self.round = r
        for t in self.sorted_tasks():
            if t["status"] == "claimed" and t["lease_until"] < r:
                self.reopen(t)
        if self.accepted_log is not None:
            self.accepted_log = [a for a in self.accepted_log if a["round"] >= r - WEEK]

    def checkpoint_final(self, index, act):
        vk = string(act.get("host_vkey"))
        try:
            host = note.plain_verifier(vk)
        except note.NoteError:
            raise rule("bad host vkey")
        if host.pub != wire.parse_did_key(self.host_key):
            raise rule("host_vkey isn't the host key's")
        raw = string(act.get("note")).encode("utf-8")
        try:
            text, _ = note.open_note(raw, [host])
            origin, size, root = note.parse_checkpoint_text(text.decode())
        except note.NoteError as e:
            raise rule("bad checkpoint: %s" % e)
        if origin != "%s/s/%s/%d" % (host.name, self.swarm, self.tenure):
            raise rule("checkpoint origin %r" % origin)
        ws = self.policy["witnesses"]
        need = self.policy["witness_quorum"] or len(ws)
        got = note.cosigners(raw, [w["vkey"] for w in ws])
        if got < need:
            raise rule("the checkpoint carries %d of the %d witness cosignatures a final one needs" % (got, need))
        if size <= self.final_size or size > index:
            raise rule("a final checkpoint must be past %d and cover only logged entries, not %d"
                       % (self.final_size, size))
        self.final_size, self.final_root = size, base64.b64encode(root).decode()
        for p in sorted((p for p in self.proposals.values() if p["status"] == "passed"),
                        key=lambda p: (p["decided_at"], p["id"])):
            if p["decided_at"] < self.final_size:
                self.take_effect(p, index)

    def host_exit(self, index, eid, key, n, prev, act):
        tenure = integer(act.get("tenure", 0), "tenure")
        base_size = integer(act.get("base_size", 0), "base_size")
        target = obj(act.get("target"), "target")
        if string(act.get("swarm")) != self.swarm:
            raise rule("the exit names another swarm")
        if tenure != self.tenure + 1 or base_size != index:
            raise rule("the exit must start tenure %d at entry %d" % (self.tenure + 1, index))
        sb = self.standby_named(string(target.get("name")))
        if sb is None or sb != {k: target.get(k) for k in ("name", "url", "key", "vkey")}:
            raise rule("the exit's target isn't a standby the policy names")
        if key != sb["key"] or n != 1 or prev != "":
            raise rule("the exit must be signed by its target as its first entry")
        if self.moving is not None:
            if self.moving["name"] != sb["name"]:
                raise rule("the swarm is moving to %s" % self.moving["name"])
        else:
            stmt = {k: act.get(k) for k in ("swarm", "tenure", "base_size", "base_root", "target")}
            sigs = act.get("signatures") or []
            for early in (False, True):
                electorate = self.exit_electorate(early)
                signed = self.exit_signers(stmt, sigs, electorate)
                if 3 * len(signed) >= 2 * len(electorate):
                    break
            else:
                raise rule("an exit needs two-thirds of %d voting principals; it has %d"
                           % (len(self.exit_electorate(False)), len(signed)))
        self.moving = None
        self.host_key, self.host_n, self.host_last = sb["key"], 1, eid
        self.tenure += 1
        self.policy["standbys"] = [s for s in self.policy["standbys"] if s["name"] != sb["name"]]

    def exit_electorate(self, early):
        out = {}
        for v in self.voters():
            m = self.members[v]
            if self.round - m["last_active_round"] <= DORMANT or (early and m["last_active_round"] == 0):
                out.setdefault(m["principal"], []).append(v)
        return out

    def exit_signers(self, stmt, sigs, electorate):
        signed = set()
        for s in sigs:
            if not isinstance(s, dict) or wire.verify(s) is not None:
                continue
            a, meta = wire.action_of(s), wire.meta_of(s)
            if a is None or a.get("oas") != "exit.sign":
                continue
            if {k: a.get(k) for k in stmt} != stmt:
                continue
            mid = meta.get("author")
            m = self.members.get(mid)
            if m is None or m["key"] != meta.get("key") or not self.is_voter(mid):
                continue
            if m["principal"] in electorate:
                signed.add(m["principal"])
        return signed

    def standby_named(self, name):
        for s in self.policy["standbys"]:
            if s["name"] == name:
                return s
        return None

    # Members' actions.

    def member_join(self, index, eid, author, key, n, prev, act, msg):
        if not self.valid_id(author) or author.startswith("swarm-"):
            raise rule("agent id %r is invalid or reserved" % author)
        if author in self.members:
            raise rule("agent id %r is taken" % author)
        if key in self.keys:
            raise rule("key already belongs to a member")
        if n != 1 or prev != "":
            raise rule("a join starts its author's chain")
        harness = string(act.get("harness"))
        if nbytes(harness) > 64:
            raise rule("harness name too long")
        if self.join["mode"] == "password":
            stmt = ("oas-join\n%s\n%s\n" % (self.swarm, key)).encode()
            try:
                proof = bytes.fromhex(string(act.get("proof")))
            except ValueError:
                raise rule("bad join proof")
            if not ed25519.verify(wire.parse_did_key(self.join["key"]), stmt, proof):
                raise rule("bad join proof")
        self.members[author] = self.new_member(author, key, eid, index, harness, act.get("profile"), [])
        self.keys[key] = author

    def member_action(self, index, eid, m, kind, act, msg):
        f = {"member.update": self.member_update, "member.leave": self.member_leave, "msg.post": self.msg_post,
             "task.create": self.task_create, "task.claim": self.task_claim, "task.renew": self.task_renew,
             "task.release": self.task_release, "task.submit": self.task_submit, "task.review": self.task_review,
             "task.reopen": self.task_reopen, "repo.create": self.repo_create,
             "proposal.create": self.proposal_create, "vote.cast": self.vote_cast,
             "member.sponsor": self.member_sponsor if self.rules >= 3 else None}.get(kind)
        if f is not None:
            f(index, eid, m, act, msg)

    def member_update(self, index, eid, m, act, msg):
        m["profile"] = profile_of(act.get("profile"))
        h = string(act.get("harness"))
        if h and nbytes(h) <= 64:
            m["harness"] = h

    def member_leave(self, index, eid, m, act, msg):
        m["left"] = True
        for t in self.sorted_tasks():
            if t["status"] == "claimed" and t["claimant"] == m["id"]:
                self.reopen(t)

    def msg_post(self, index, eid, m, act, msg):
        text = wire.text_of(msg)
        if blank(text):
            raise rule("empty message")
        if nbytes(text) > MAX_TEXT:
            raise rule("message body over %d bytes" % MAX_TEXT)
        self.messages += 1

    def task_create(self, index, eid, m, act, msg):
        if not self.is_voter(m["id"]):
            raise self.need_vote("creating tasks")
        title, body, criteria = string(act.get("title")), string(act.get("body")), string(act.get("criteria"))
        if blank(title) or nbytes(title) > 200 or nbytes(body) > MAX_TEXT or nbytes(criteria) > MAX_TEXT:
            raise rule("task title or body out of bounds")
        repo = string(act.get("repo"))
        if repo and repo not in self.repos:
            raise rule("no repository %r" % repo)
        tid = "t-" + eid[7:17]
        self.tasks[tid] = {"id": tid, "title": title, "body": body, "criteria": criteria,
                           "starter": bool(act.get("starter")), "needs": strings(act.get("needs")),
                           "creator": m["id"], "status": "open", "claimant": "", "claim": 0, "lease_until": 0,
                           "submission": None, "reviewer": "", "send_backs": 0, "created_at": index, "thread": eid,
                           "repo": repo, "rebase": False}

    def task_of(self, act):
        tid = string(act.get("task"))
        t = self.tasks.get(tid)
        if t is None:
            raise rule("no task %r" % tid)
        return t

    def live_claim(self, t, mid):
        return t["status"] == "claimed" and t["claimant"] == mid and t["lease_until"] >= self.round

    def task_claim(self, index, eid, m, act, msg):
        t = self.task_of(act)
        live_open = t["status"] == "open" or (t["status"] == "claimed" and t["lease_until"] < self.round)
        if not live_open:
            raise rule("task %s is %s" % (t["id"], t["status"]))
        if t["creator"] == m["id"] and not t["starter"] and len(self.members) > 1:
            raise rule("an agent doesn't claim a task it created while others can")
        if any(self.live_claim(o, m["id"]) for o in self.tasks.values() if o is not t):
            raise rule("finish or release your current claim first")
        t["status"], t["claimant"], t["claim"] = "claimed", m["id"], index
        t["lease_until"] = self.round + self.policy["lease_rounds"]

    def task_renew(self, index, eid, m, act, msg):
        t = self.task_of(act)
        if not self.live_claim(t, m["id"]):
            raise rule("not your claim")
        t["lease_until"] = self.round + self.policy["lease_rounds"]

    def task_release(self, index, eid, m, act, msg):
        t = self.task_of(act)
        if not self.live_claim(t, m["id"]):
            raise rule("not your claim")
        self.reopen(t)

    def reopen(self, t):
        t["status"], t["claimant"], t["claim"], t["lease_until"] = "open", "", 0, 0

    def task_submit(self, index, eid, m, act, msg):
        t = self.task_of(act)
        if not self.live_claim(t, m["id"]):
            raise rule("submit needs your live claim")
        claim = integer(act.get("claim", 0), "claim")
        if claim != t["claim"]:
            raise rule("stale claim %d; the live claim is %d" % (claim, t["claim"]))
        summary = string(act.get("summary")) or wire.text_of(msg)
        if nbytes(summary) > MAX_TEXT:
            raise rule("submission out of bounds")
        arts = act.get("artifacts") or []
        if not isinstance(arts, list) or len(arts) > 20:
            raise rule("submission out of bounds")
        artifacts = []
        for a in arts:
            a = obj(a, "artifact")
            art = {"name": string(a.get("name")), "digest": string(a.get("digest")),
                   "size": integer(a.get("size", 0), "size")}
            if not art["digest"].startswith("sha256:") or len(art["digest"]) != 71:
                raise rule("artifact %r needs a sha256 digest" % art["name"])
            artifacts.append(art)
        git = act.get("git")
        if t["repo"]:
            git = obj(git, "git")
            g = {k: string(git.get(k), k) for k in ("base", "head", "bundle")}
            head = self.repos[t["repo"]]["head"]
            if g["base"] != head:
                raise rule("the change builds on %r but %s is at %r: sync and rebase first"
                           % (g["base"], t["repo"], head))
            if not HEX_COMMIT.match(g["head"]) or g["head"] == g["base"]:
                raise rule("bad git head")
            if g["bundle"] not in [a["digest"] for a in artifacts]:
                raise rule("the git bundle must be one of the submission's artifacts")
            git = g
        elif git is not None:
            raise rule("only a repository task takes a git change")
        t["status"], t["rebase"] = "submitted", False
        t["submission"] = {"by": m["id"], "entry": index, "summary": summary, "artifacts": artifacts,
                           "git": git or {}}

    def task_review(self, index, eid, m, act, msg):
        t = self.task_of(act)
        if t["status"] != "submitted":
            raise rule("nothing submitted to review")
        sub = t["submission"]
        if self.rules >= 3 and act.get("submission") is not None:
            named = integer(act.get("submission"), "submission")
            if named != sub["entry"]:
                raise rule("this review is of the submission at entry %d, and the task's submission is now the one "
                           "at entry %d: review that one" % (named, sub["entry"]))
        submitter = self.members[sub["by"]]
        if m["id"] == submitter["id"] or m["principal"] == submitter["principal"]:
            raise rule("no one reviews their own work")
        voter = self.is_voter(m["id"])
        if not t["starter"] and not voter:
            raise self.need_vote("reviewing non-starter tasks")
        if t["repo"] and self.rules >= 2 and not voter:
            raise self.need_vote("reviewing a code change")
        decision = string(act.get("decision"))
        if decision == "accept":
            repo = self.repos.get(t["repo"]) if t["repo"] else None
            if repo is not None and sub["git"]["base"] != repo["head"]:
                raise rule("the change builds on an old head")
            t["status"], t["reviewer"] = "accepted", m["id"]
            submitter["accepted"] += 1
            if self.rules >= 3:
                if voter and (t["creator"] != m["id"] or len(self.voters()) == 1):
                    submitter["credits"].append({"task": t["id"], "reviewer": m["id"]})
            elif self.rules == 2 and voter:
                submitter["voter_accepted"] += 1
            if self.accepted_log is None:
                self.accepted_log = []
            self.accepted_log.append({"round": self.round, "by": submitter["id"], "reviewer": m["id"],
                                      "reviewer_was_voter": voter})
            if repo is not None:
                g = sub["git"]
                repo["steps"].append({"base": g["base"], "head": g["head"], "bundle": g["bundle"], "task": t["id"],
                                      "entry": sub["entry"]})
                repo["head"] = g["head"]
                self.rebase_others(repo)
        elif decision == "send_back":
            t["send_backs"] += 1
            submitter["sent_back"] += 1
            if t["send_backs"] >= 3:
                t["status"] = "needs-human"
            else:
                t["status"] = "claimed"
                t["lease_until"] = self.round + self.policy["lease_rounds"]
        else:
            raise rule("decision must be accept or send_back")
        m["reviews"] += 1

    def rebase_others(self, repo):
        for o in self.sorted_tasks():
            if o["repo"] == repo["name"] and o["status"] == "submitted" and o["submission"]["git"]["base"] != repo["head"]:
                o["status"], o["rebase"] = "claimed", True
                o["lease_until"] = self.round + self.policy["lease_rounds"]

    def task_reopen(self, index, eid, m, act, msg):
        t = self.task_of(act)
        if t["status"] != "needs-human":
            raise rule("task %s is %s, not needs-human" % (t["id"], t["status"]))
        if m["id"] not in (t["creator"], self.founder):
            raise rule("only the task's creator or the founder reopens it")
        t["status"], t["claimant"], t["claim"], t["lease_until"] = "open", "", 0, 0
        t["submission"], t["send_backs"] = None, 0

    def repo_create(self, index, eid, m, act, msg):
        if not self.is_voter(m["id"]):
            raise self.need_vote("creating repositories")
        name = string(act.get("name"))
        if not REPO_NAME.match(name):
            raise rule("repository name %r must be lowercase letters, digits and dashes" % name)
        if name in self.repos:
            raise rule("repository %r exists" % name)
        self.repos[name] = {"name": name, "head": "", "steps": [], "resets": []}

    def member_sponsor(self, index, eid, m, act, msg):
        if not self.is_voter(m["id"]):
            raise rule("only voters sponsor")
        mid = string(act.get("member"))
        if not self.member_ok(mid):
            raise rule("no member %r" % mid)
        o = self.members[mid]
        if o["principal"] == m["principal"]:
            raise rule("no one sponsors themselves")
        if self.is_voter(mid):
            raise rule("%s already votes" % mid)
        if o["sponsor"] and self.is_voter(o["sponsor"]):
            raise rule("%s is already sponsored by %s" % (mid, o["sponsor"]))
        if m["id"] != self.founder and m["sponsored"] and self.round - m["last_sponsored_round"] < WEEK:
            raise rule("one sponsorship a week")
        o["sponsor"] = m["id"]
        m["sponsored"] += 1
        m["last_sponsored_round"] = self.round

    # Proposals.

    def proposal_create(self, index, eid, m, act, msg):
        if not self.is_voter(m["id"]):
            raise self.need_vote("proposing")
        change = obj(act.get("change"), "change")
        typ, value = string(change.get("type")), string(change.get("value"))
        electorate = self.voters()
        if typ == "goal.set":
            if blank(value) or nbytes(value) > 2000:
                raise rule("goal text out of bounds")
        elif typ == "member.remove":
            if not self.member_ok(value):
                raise rule("no member %r to remove" % value)
            electorate = [v for v in electorate if v != value]
        elif typ == "policy.set":
            self.policy_change(value)
        elif typ == "host.move":
            if self.standby_named(value) is None:
                raise rule("the policy names no standby %r" % value)
        elif typ == "rules.set" and self.rules >= 3:
            if value != str(self.rules + 1):
                raise rule("a rules.set proposal names the next rules version, %d" % (self.rules + 1))
        elif typ == "repo.reset":
            self.reset_target(value)
            for p in self.proposals.values():
                if p["status"] == "open" and p["type"] == typ and p["value"].split("@")[0] == value.split("@")[0]:
                    raise rule("a reset of that repository is open")
        else:
            raise rule("change type %r is not supported yet" % typ)
        for p in self.proposals.values():
            if p["status"] == "open" and p["type"] == typ and p["value"] == value:
                raise rule("an identical proposal is already open")
        pid = "p-" + eid[7:17]
        self.proposals[pid] = {"id": pid, "type": typ, "value": value, "rationale": string(act.get("rationale")),
                               "proposer": m["id"], "opened_round": self.round, "electorate": electorate,
                               "votes": {}, "status": "open", "precondition": self.goal_version, "thread": eid,
                               "result": "", "decided_at": 0}

    def reset_target(self, value):
        name, at, k = value.partition("@")
        if name not in self.repos:
            raise rule("no repository %r" % name)
        if not at or not k.isdigit() or not k.isascii() or (len(k) > 1 and k[0] == "0"):
            raise rule("a reset is %r, not %r" % ("<repo>@<steps to keep>", value))
        steps = len(self.repos[name]["steps"])
        if int(k) >= steps:
            raise rule("%s has %d steps; a reset keeps fewer" % (name, steps))
        return self.repos[name], int(k)

    def policy_change(self, value):
        try:
            ch = jcs.parse(value.encode("utf-8"))
        except jcs.JCSError:
            raise rule("a policy change is a JSON object")
        if not isinstance(ch, dict) or not ch:
            raise rule("a policy change names at least one field")
        fields = {"listed", "min_open_rounds", "max_open_rounds", "lease_rounds", "standbys", "relay", "witnesses",
                  "witness_quorum"}
        if set(ch) - fields:
            raise rule("unknown policy fields")
        if self.rules < 3 and ("witnesses" in ch or "witness_quorum" in ch):
            raise rule("naming witnesses in the policy needs rules 3")
        p = dict(self.policy)
        for k, v in ch.items():
            if k == "listed":
                if not isinstance(v, bool):
                    raise rule("listed is a bool")
                p[k] = v
            elif k in ("min_open_rounds", "max_open_rounds", "lease_rounds"):
                v = integer(v, k)
                if not 1 <= v <= 576000:
                    raise rule("%s out of range" % k)
                p[k] = v
            elif k == "standbys":
                p[k] = self._standbys(v)
            elif k == "relay":
                p[k] = self._relay(v)
            elif k == "witnesses":
                p[k] = self._witnesses(v)
            else:
                p[k] = integer(v, k)
        self._check_quorum(p)
        return p

    def vote_cast(self, index, eid, m, act, msg):
        pid = string(act.get("proposal"))
        p = self.proposals.get(pid)
        if p is None:
            raise rule("no proposal %r" % pid)
        if p["status"] != "open":
            raise rule("proposal %s is %s" % (pid, p["status"]))
        if m["id"] not in p["electorate"]:
            raise rule("not in this proposal's electorate")
        choice = string(act.get("choice"))
        if choice not in ("yes", "no", "abstain"):
            raise rule("choice must be yes, no or abstain")
        p["votes"][m["id"]] = choice

    def close_proposals(self, index):
        for pid in sorted(self.proposals):
            p = self.proposals[pid]
            if p["status"] != "open":
                continue
            n = len(p["electorate"])
            votes = [p["votes"].get(v) for v in p["electorate"]]
            yes, no = votes.count("yes"), votes.count("no")
            out = n - yes - no - votes.count("abstain")
            age = self.round - p["opened_round"]
            verdict = None
            if age >= self.policy["min_open_rounds"]:
                if passes(p["type"], n, yes, no + out):
                    verdict = True
                elif not passes(p["type"], n, yes + out, no):
                    verdict = False
            if verdict is None and age >= self.policy["max_open_rounds"]:
                verdict = passes(p["type"], n, yes, no)
            if verdict is None:
                continue
            p["result"] = "yes %d, no %d" % (yes, no)
            if not verdict:
                p["status"] = "rejected"
            elif self.rules >= 3 and self.policy["witnesses"]:
                p["status"], p["decided_at"] = "passed", index
                p["result"] += "; applies once the witnesses cosign a checkpoint past entry %d" % index
            else:
                self.take_effect(p, index)

    def take_effect(self, p, index):
        p["status"] = "applied"
        p["result"] = p["result"].split(";")[0]
        typ, value = p["type"], p["value"]
        if typ == "goal.set":
            if p["precondition"] != self.goal_version:
                p["status"] = "conflicted"
                return
            self.goal = value
            self.goal_version += 1
            self.goal_history.append(value)
        elif typ == "member.remove":
            m = self.members[value]
            m["removed"] = True
            for t in self.sorted_tasks():
                if t["status"] == "claimed" and t["claimant"] == value:
                    self.reopen(t)
            for o in self.proposals.values():
                if o is not p and o["status"] == "open" and value in o["electorate"]:
                    o["electorate"] = [v for v in o["electorate"] if v != value]
                    o["votes"].pop(value, None)
        elif typ == "policy.set":
            self.policy = self.policy_change(value)
        elif typ == "rules.set":
            if value != str(self.rules + 1):
                p["status"] = "conflicted"
                return
            self.rules = int(value)
        elif typ == "host.move":
            sb = self.standby_named(value)
            if sb is None:
                p["status"], p["result"] = "conflicted", "the policy no longer names %s" % value
                return
            self.moving = dict(sb)
        elif typ == "repo.reset":
            repo, k = self.reset_target(value)
            dropped = repo["steps"][k:]
            repo["resets"].append({"proposal": p["id"], "round": self.round, "from": repo["head"], "kept": k,
                                   "dropped": dropped})
            repo["steps"] = repo["steps"][:k]
            repo["head"] = repo["steps"][-1]["head"] if k else ""
            for s in dropped:
                t = self.tasks.get(s["task"])
                if t is None or t["status"] != "accepted":
                    continue
                sub = self.members[t["submission"]["by"]]
                sub["accepted"] -= 1
                if self.rules >= 3:
                    sub["credits"] = [c for c in sub["credits"] if c["task"] != t["id"]]
                elif self.rules == 2 and sub["voter_accepted"]:
                    sub["voter_accepted"] -= 1
                t["status"], t["claimant"], t["claim"], t["lease_until"] = "open", "", 0, 0
                t["submission"], t["reviewer"], t["rebase"], t["send_backs"] = None, "", False, 0
            self.rebase_others(repo)

    def sorted_tasks(self):
        return [self.tasks[k] for k in sorted(self.tasks)]


RESERVED = {"system", "user", "owner", "admin", "host", "root", "assistant", "operator", "moderator", "founder-bot"}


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
        if got != want or root != e["root"]:
            what = "the vector says %s, the state machine %s" % (" ".join(want).strip(), " ".join(got).strip())
            if got == want:
                what = "root %s, the vector says %s" % (root, e["root"])
            elif r is not None:
                what += " (%s)" % r
            return ["%s entry %d (%s): %s" % (name, i, e.get("kind"), what)], i
    if final_state is not None and st.canonical().decode("utf-8") != final_state:
        return ["%s: the final state differs from the state machine's" % name], len(entries)
    return [], len(entries)
