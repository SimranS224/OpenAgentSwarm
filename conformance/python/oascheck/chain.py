"""What a checker without the state machine can check in a state log: bytes, ids, signatures, actions, the swarm
id, and every author's and the host's chain, refusal classes included, and that the final state agrees."""

import hashlib

from . import jcs, wire

CLASSES = {"signature", "no_action", "no_genesis", "wrong_swarm", "newer_rules", "host_chain", "moving",
           "not_member", "author_chain", "rule"}
HOST_KINDS = {"clock.tick", "checkpoint.final"}

# What the chain model predicts for an entry: a verdict and class it is sure of, or MAYBE when the chains allow the
# entry and only the rest of the rules decide.
MAYBE = ("maybe", "")


class Replica:
    def __init__(self):
        self.swarm = None
        self.host_key, self.host_n, self.host_last = "", 0, ""
        self.members, self.keys = {}, set()
        self.stopped = False

    def predict(self, i, msg, eid):
        """The outcome the chains imply, and whether a later check of the rules (moving, newer_rules) may take
        precedence over it."""
        if wire.verify(msg) is not None:
            return ("refused", "signature"), False
        act = wire.action_of(msg)
        if act is None:
            return ("refused", "no_action"), False
        meta = wire.meta_of(msg)
        kind, author, key = act["oas"], meta.get("author"), meta.get("key")
        n, prev = meta.get("n"), meta.get("prev", "")
        if kind == "swarm.genesis":
            if self.swarm is None and i == 0 and n == 1 and prev == "":
                return MAYBE, False
            return ("refused", "rule"), False
        if self.swarm is None:
            return ("refused", "no_genesis"), False
        if meta.get("swarm") != self.swarm:
            return ("refused", "wrong_swarm"), False
        if self.stopped:
            return ("refused", "newer_rules"), False
        if kind in HOST_KINDS:
            if key != self.host_key:
                return ("refused", "rule"), True
            if n != self.host_n + 1 or prev != self.host_last:
                return ("refused", "host_chain"), True
            return MAYBE, True
        if kind == "host.exit":
            return MAYBE, True
        if kind == "member.join":
            if author in self.members or key in self.keys or n != 1 or prev != "":
                return ("refused", "rule"), True
            return MAYBE, True
        m = self.members.get(author)
        if m is None or m["key"] != key or m["left"] or m["removed"]:
            return ("refused", "not_member"), True
        if n != m["n"] + 1 or prev != m["last"]:
            return ("refused", "author_chain"), True
        return MAYBE, True

    def apply(self, i, msg, eid):
        """Follows an entry the vector says the rules applied."""
        act, meta = wire.action_of(msg), wire.meta_of(msg)
        kind, author, key, n = act["oas"], meta.get("author"), meta.get("key"), meta.get("n")
        if kind == "swarm.genesis":
            self.swarm, self.host_key = wire.swarm_id(eid), act.get("host_key")
            self.members[author] = {"key": key, "n": 1, "last": eid, "left": False, "removed": False}
            self.keys.add(key)
        elif kind in HOST_KINDS:
            self.host_n, self.host_last = n, eid
        elif kind == "host.exit":
            self.host_key, self.host_n, self.host_last = act["target"]["key"], 1, eid
            if key != self.host_key or n != 1 or "prev" in meta:
                return "an applied host.exit doesn't start the new host's chain with its key"
        elif kind == "member.join":
            self.members[author] = {"key": key, "n": 1, "last": eid, "left": False, "removed": False}
            self.keys.add(key)
        else:
            m = self.members[author]
            m["n"], m["last"] = n, eid
            if kind == "member.leave":
                m["left"] = True
        return None


def check_log(name, entries, final_state=None, swarm=None, predict_all=False):
    """Checks one log; returns its problems and counts: outcomes the chains predict and the vector confirms, applied
    entries whose chain held (the rules decided the rest), and refusals only the rules explain."""
    problems, counts = [], {"confirmed": 0, "chain_checked": 0, "rules_only": 0}
    rep = Replica()
    counted = 0
    last_root = None

    def bad(i, what):
        problems.append("%s entry %d: %s" % (name, i, what))

    for i, e in enumerate(entries):
        raw = e["entry"].encode("utf-8")
        last_root = e["root"]
        try:
            msg = jcs.parse(raw)
        except jcs.JCSError as x:
            bad(i, "not JSON: %s" % x)
            continue
        if jcs.canonical(msg) != raw:
            bad(i, "not canonical")
        eid = wire.digest(raw)
        if eid != e["id"]:
            bad(i, "its id isn't its hash")
        act = wire.action_of(msg)
        if (act["oas"] if act else None) != e.get("kind"):
            bad(i, "kind %r, the entry's action is %r" % (e.get("kind"), act and act["oas"]))
        verdict, cls = e["verdict"], e.get("class", "")
        if verdict not in ("applied", "refused") or (verdict == "refused") != (cls in CLASSES):
            bad(i, "verdict %r with class %r" % (verdict, cls))
            continue
        want, overridable = rep.predict(i, msg, eid)
        if want == MAYBE and predict_all:
            text_blank = act and act["oas"] == "msg.post" and wire.text_of(msg).strip() == ""
            want = ("refused", "rule") if text_blank else ("applied", "")
        got = (verdict, cls)
        if got == want:
            counts["confirmed"] += 1
        elif want == MAYBE and verdict == "applied":
            counts["chain_checked"] += 1
        elif want == MAYBE and (cls in ("rule", "moving", "newer_rules") or (
                cls == "not_member" and act["oas"] not in HOST_KINDS | {"swarm.genesis", "host.exit", "member.join"})):
            counts["rules_only"] += 1
        elif overridable and not predict_all and cls in ("moving", "newer_rules"):
            counts["rules_only"] += 1
        elif overridable and not predict_all and cls == "not_member" and want[1] == "author_chain":
            counts["rules_only"] += 1  # a member the rules removed by a vote, which the chains can't see
        else:
            bad(i, "the vector says %s %s; the chains say %s %s" % (verdict, cls, want[0], want[1]))
            continue
        if cls == "not_member" and act:
            m = rep.members.get(wire.meta_of(msg).get("author"))
            if m and m["key"] == wire.meta_of(msg).get("key") and not m["left"]:
                m["removed"] = True
        if cls == "newer_rules":
            rep.stopped = True
        else:
            counted = i + 1
        if verdict == "applied":
            why = rep.apply(i, msg, eid)
            if why:
                bad(i, why)
    if swarm is not None and swarm != (rep.swarm or ""):
        problems.append("%s: swarm %s, the genesis gives %s" % (name, swarm, rep.swarm))
    if final_state is not None:
        problems += check_final(name, final_state, last_root, rep, counted)
    return problems, counts


def check_final(name, final_state, last_root, rep, counted):
    problems = []
    raw = final_state.encode("utf-8")
    if "sha256:" + hashlib.sha256(raw).hexdigest() != last_root:
        problems.append("%s: the final state doesn't hash to the last root" % name)
    try:
        st = jcs.parse(raw)
    except jcs.JCSError as e:
        return problems + ["%s: the final state isn't JSON: %s" % (name, e)]
    if jcs.canonical(st) != raw:
        problems.append("%s: the final state isn't canonical" % name)
    if st.get("swarm") != (rep.swarm or ""):
        problems.append("%s: the final state's swarm differs" % name)
    if st.get("entries") != counted:
        problems.append("%s: the final state counts %r entries, the log %d" % (name, st.get("entries"), counted))
    if (st.get("host_key"), st.get("host_n"), st.get("host_last")) != (rep.host_key, rep.host_n, rep.host_last):
        problems.append("%s: the final state's host chain differs from the log's" % name)
    for mid, m in rep.members.items():
        got = (st.get("members") or {}).get(mid)
        if got is None:
            problems.append("%s: member %s missing from the final state" % (name, mid))
            continue
        if (got.get("key"), got.get("n"), got.get("last")) != (m["key"], m["n"], m["last"]):
            problems.append("%s: member %s's chain differs from the log's" % (name, mid))
        if m["left"] and not got.get("left"):
            problems.append("%s: member %s left but the final state doesn't say so" % (name, mid))
    return problems
