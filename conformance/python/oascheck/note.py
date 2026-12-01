"""Signed notes (c2sp.org/signed-note), checkpoints (c2sp.org/tlog-checkpoint) and cosignature/v1 witness lines."""

import base64
import hashlib

from . import ed25519
from .encoding import b64_canonical, b64_decode

TYPE_ED25519 = 0x01
TYPE_COSIGNATURE = 0x04
DASH = "\N{EM DASH} "


class NoteError(ValueError):
    pass


def valid_name(name):
    return name != "" and "+" not in name and not any(ch.isspace() for ch in name)


def key_id(name, key_type, pub):
    return int.from_bytes(hashlib.sha256(name.encode() + b"\n" + bytes([key_type]) + pub).digest()[:4], "big")


def vkey(name, key_type, pub):
    return "%s+%08x+%s" % (name, key_id(name, key_type, pub), base64.b64encode(bytes([key_type]) + pub).decode())


def cosigned_message(timestamp, text):
    return b"cosignature/v1\ntime " + str(timestamp).encode() + b"\n" + text


class Verifier:
    def __init__(self, name, key_type, pub):
        self.name, self.key_type, self.pub = name, key_type, pub
        self.id = key_id(name, key_type, pub)

    def verify(self, text, sig):
        if self.key_type == TYPE_ED25519:
            return ed25519.verify(self.pub, text, sig)
        if len(sig) != 72:
            return False
        return ed25519.verify(self.pub, cosigned_message(int.from_bytes(sig[:8], "big"), text), sig[8:])


def _split(vk):
    name, _, rest = vk.partition("+")
    hex_id, _, b64 = rest.partition("+")
    return name, hex_id, b64


def plain_verifier(vk):
    """A plain Ed25519 note key, as golang.org/x/mod/sumdb/note reads one."""
    name, hex_id, b64 = _split(vk)
    try:
        key = b64_decode(b64)
        kid = int(hex_id, 16)
    except ValueError:
        raise NoteError("malformed verifier key")
    if len(hex_id) != 8 or not valid_name(name) or not key:
        raise NoteError("malformed verifier key")
    if kid != int.from_bytes(hashlib.sha256(name.encode() + b"\n" + key).digest()[:4], "big"):
        raise NoteError("verifier key ID doesn't match")
    if key[0] != TYPE_ED25519 or len(key) != 33:
        raise NoteError("not an Ed25519 verifier key")
    return Verifier(name, TYPE_ED25519, key[1:])


def any_verifier(vk):
    """A plain Ed25519 key or a cosignature/v1 key."""
    try:
        return plain_verifier(vk)
    except NoteError:
        pass
    name, hex_id, b64 = _split(vk)
    if len(hex_id) != 8 or not valid_name(name):
        raise NoteError("malformed verifier key")
    try:
        kid = int(hex_id, 16)
        raw = b64_canonical(b64)
    except ValueError:
        raise NoteError("malformed verifier key")
    if not raw or raw[0] != TYPE_COSIGNATURE or len(raw) != 33:
        raise NoteError("unsupported verifier key")
    if key_id(name, TYPE_COSIGNATURE, raw[1:]) != kid:
        raise NoteError("verifier key ID doesn't match")
    return Verifier(name, TYPE_COSIGNATURE, raw[1:])


def witness_verifiers(vk):
    """The verifiers that count as a witness's signature: a cosignature/v1 key's own, or a plain key's and the
    cosignature/v1 key with its name and public key."""
    v = any_verifier(vk)
    if v.key_type == TYPE_COSIGNATURE:
        return [v]
    return [v, Verifier(v.name, TYPE_COSIGNATURE, v.pub)]


def open_note(msg, verifiers):
    """Returns the note's text and the name and key ID of each signature that verified, or raises NoteError."""
    try:
        s = msg.decode("utf-8")
    except UnicodeDecodeError:
        raise NoteError("malformed note")
    if any(ord(ch) < 0x20 and ch != "\n" for ch in s):
        raise NoteError("malformed note")
    split = msg.rfind(b"\n\n")
    if split < 0:
        raise NoteError("malformed note")
    text, sigs = msg[:split + 1], msg[split + 2:]
    if not sigs or not sigs.endswith(b"\n"):
        raise NoteError("malformed note")
    known = {}
    for v in verifiers:
        known.setdefault((v.name, v.id), v)
    seen, signers, count = set(), [], 0
    for line in sigs[:-1].decode().split("\n"):
        if not line.startswith(DASH):
            raise NoteError("malformed note")
        name, _, b64 = line[len(DASH):].partition(" ")
        try:
            sig = b64_decode(b64)
        except ValueError:
            raise NoteError("malformed note")
        if not valid_name(name) or b64 == "" or len(sig) < 5:
            raise NoteError("malformed note")
        count += 1
        if count > 100:
            raise NoteError("malformed note")
        kid = int.from_bytes(sig[:4], "big")
        v = known.get((name, kid))
        if v is None or (name, kid) in seen:
            continue
        seen.add((name, kid))
        if not v.verify(text, sig[4:]):
            raise NoteError("invalid signature for key %s" % name)
        signers.append((name, kid))
    if not signers:
        raise NoteError("note has no verifiable signatures")
    return text, signers


def parse_size(s):
    if s == "" or (len(s) > 1 and s[0] == "0") or not s.isascii() or not s.isdigit():
        raise NoteError("%r isn't a tree size" % s)
    n = int(s)
    if n >= 2**63:
        raise NoteError("tree size out of range")
    return n


def parse_checkpoint_text(text):
    if not text.endswith("\n"):
        raise NoteError("malformed checkpoint")
    lines = text[:-1].split("\n")
    if len(lines) < 3 or "" in lines:
        raise NoteError("malformed checkpoint")
    size = parse_size(lines[1])
    try:
        root = b64_canonical(lines[2])
    except ValueError:
        raise NoteError("bad checkpoint root")
    if len(root) != 32:
        raise NoteError("bad checkpoint root")
    return lines[0], size, root


def parse_checkpoint(msg, host_vkey, witness_vkeys):
    """Verifies a checkpoint against the host's key and the witnesses' and parses it: origin, size, root, signers."""
    host = plain_verifier(host_vkey)
    vs = [host]
    for wk in witness_vkeys:
        vs += witness_verifiers(wk)
    text, signers = open_note(msg, vs)
    if (host.name, host.id) not in signers:
        raise NoteError("checkpoint not signed by the host")
    origin, size, root = parse_checkpoint_text(text.decode())
    return origin, size, root, [name for name, _ in signers]


def cosigners(msg, vkeys):
    """How many of vkeys cosigned the note: those it opens against alone."""
    n = 0
    for vk in vkeys:
        try:
            vs = witness_verifiers(vk)
        except NoteError:
            continue
        for v in vs:
            try:
                open_note(msg, [v])
            except NoteError:
                continue
            n += 1
            break
    return n
