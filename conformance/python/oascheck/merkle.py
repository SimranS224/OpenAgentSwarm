"""RFC 6962 hashing, RFC 9162's proof verification, and c2sp.org/tlog-tiles paths and tiles."""

import hashlib

EMPTY = hashlib.sha256(b"").digest()


def leaf_hash(leaf):
    return hashlib.sha256(b"\x00" + leaf).digest()


def node_hash(left, right):
    return hashlib.sha256(b"\x01" + left + right).digest()


def root(leaf_hashes):
    """The Merkle tree hash of a list of leaf hashes (RFC 6962 section 2.1)."""
    n = len(leaf_hashes)
    if n == 0:
        return EMPTY
    if n == 1:
        return leaf_hashes[0]
    k = 1
    while k * 2 < n:
        k *= 2
    return node_hash(root(leaf_hashes[:k]), root(leaf_hashes[k:]))


def verify_inclusion(leaf, index, size, proof, want):
    """RFC 9162 section 2.1.3.2."""
    if index < 0 or index >= size:
        return False
    fn, sn, r = index, size - 1, leaf_hash(leaf)
    for p in proof:
        if sn == 0:
            return False
        if fn & 1 or fn == sn:
            r = node_hash(p, r)
            if not fn & 1:
                while True:
                    fn, sn = fn >> 1, sn >> 1
                    if fn & 1 or fn == 0:
                        break
        else:
            r = node_hash(r, p)
        fn, sn = fn >> 1, sn >> 1
    return sn == 0 and r == want


def verify_consistency(old_size, new_size, old_root, new_root, proof):
    """RFC 9162 section 2.1.4.2, for sizes of at least 1."""
    if old_size < 1 or old_size > new_size:
        return False
    if old_size == new_size:
        return not proof and old_root == new_root
    if old_size & (old_size - 1) == 0:
        proof = [old_root] + list(proof)
    if not proof:
        return False
    fn, sn = old_size - 1, new_size - 1
    while fn & 1:
        fn, sn = fn >> 1, sn >> 1
    fr = sr = proof[0]
    for c in proof[1:]:
        if sn == 0:
            return False
        if fn & 1 or fn == sn:
            fr, sr = node_hash(c, fr), node_hash(c, sr)
            if not fn & 1:
                while True:
                    fn, sn = fn >> 1, sn >> 1
                    if fn & 1 or fn == 0:
                        break
        else:
            sr = node_hash(sr, c)
        fn, sn = fn >> 1, sn >> 1
    return sn == 0 and fr == old_root and sr == new_root


def tile_index(n):
    """A tile index in three-digit groups, all but the last marked with x."""
    groups = []
    while True:
        groups.append("%03d" % (n % 1000))
        n //= 1000
        if n == 0:
            break
    return "/".join(["x" + g for g in reversed(groups[1:])] + [groups[0]])


def tile_path(level, index, width):
    base = "tile/entries/" if level == -1 else "tile/%d/" % level
    return base + tile_index(index) + ("" if width == 256 else ".p/%d" % width)


def parse_tile_path(path):
    rest = path[len("tile/"):]
    head, _, rest = rest.partition("/")
    level = -1 if head == "entries" else int(head)
    width = 256
    if ".p/" in rest:
        rest, _, w = rest.partition(".p/")
        width = int(w)
    index = 0
    for g in rest.split("/"):
        index = index * 1000 + int(g.lstrip("x"))
    return level, index, width


def tile_data(leaves, level, index, width):
    """A tile's bytes from a log's entries: subtree hashes at height 8 * level, or an entry bundle."""
    if level == -1:
        out = b""
        for i in range(index * 256, index * 256 + width):
            out += len(leaves[i]).to_bytes(2, "big") + leaves[i]
        return out
    span = 256 ** level
    hashes = [leaf_hash(x) for x in leaves]
    out = b""
    for j in range(index * 256, index * 256 + width):
        out += root(hashes[j * span:(j + 1) * span])
    return out
