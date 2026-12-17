"""RFC 8785 JSON canonicalization: strict parsing into doubles, and the canonical writer."""

import json
import math


class JCSError(ValueError):
    pass


def _pairs(pairs):
    out = {}
    for k, v in pairs:
        if k in out:
            raise JCSError("duplicate key %r" % k)
        out[k] = v
    return out


class Repeated(dict):
    """An object whose text repeats a key, its last value kept: a reader that leaves it unread may take it, as Go's
    json.RawMessage does, but it has no canonical form."""


def pairs_keep(pairs):
    """An object_pairs_hook that keeps a repeated key's last value and marks the object Repeated."""
    out = {}
    for k, v in pairs:
        if k in out and not isinstance(out, Repeated):
            out = Repeated(out)
        out[k] = v
    return out


def _constant(name):
    raise JCSError("not JSON: " + name)


def _number(text):
    f = float(text)
    if math.isinf(f):
        raise JCSError("number out of range: " + text)
    return f


def _no_surrogates(s):
    for ch in s:
        if 0xD800 <= ord(ch) <= 0xDFFF:
            raise JCSError("lone surrogate")


def _check(v):
    if isinstance(v, str):
        _no_surrogates(v)
    elif isinstance(v, list):
        for x in v:
            _check(x)
    elif isinstance(v, dict):
        for k, x in v.items():
            _no_surrogates(k)
            _check(x)


def parse(data):
    """Parses a JSON text (bytes) as I-JSON: UTF-8, no duplicate keys, no lone surrogates, numbers as doubles."""
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError as e:
        raise JCSError("invalid UTF-8: %s" % e)
    try:
        v = json.loads(text, object_pairs_hook=_pairs, parse_constant=_constant, parse_float=_number,
                       parse_int=_number)
    except json.JSONDecodeError as e:
        raise JCSError(str(e))
    _check(v)
    return v


_SHORT = {"\b": "\\b", "\t": "\\t", "\n": "\\n", "\f": "\\f", "\r": "\\r", '"': '\\"', "\\": "\\\\"}


def _string(s):
    out = ['"']
    for ch in s:
        if ch in _SHORT:
            out.append(_SHORT[ch])
        elif ord(ch) < 0x20:
            out.append("\\u%04x" % ord(ch))
        else:
            out.append(ch)
    out.append('"')
    return "".join(out)


def number(f):
    """The ECMAScript Number::toString form of a double (RFC 8785 section 3.2.2.3)."""
    if math.isnan(f) or math.isinf(f):
        raise JCSError("NaN and the infinities aren't JSON")
    if f == 0:
        return "0"
    if f < 0:
        return "-" + number(-f)
    mant, _, exp = repr(f).partition("e")
    whole, _, frac = mant.partition(".")
    digits = (whole + frac).lstrip("0")
    stripped = digits.rstrip("0")
    k = len(stripped)
    n = k + int(exp or 0) - len(frac) + (len(digits) - k)
    if k <= n <= 21:
        return stripped + "0" * (n - k)
    if 0 < n <= 21:
        return stripped[:n] + "." + stripped[n:]
    if -6 < n <= 0:
        return "0." + "0" * -n + stripped
    e = n - 1
    sign = "+" if e >= 0 else "-"
    head = stripped if k == 1 else stripped[0] + "." + stripped[1:]
    return head + "e" + sign + str(abs(e))


def _write(v, out):
    if v is None:
        out.append("null")
    elif v is True:
        out.append("true")
    elif v is False:
        out.append("false")
    elif isinstance(v, (int, float)):
        try:
            out.append(number(float(v)))
        except OverflowError:
            raise JCSError("number out of range")
    elif isinstance(v, str):
        out.append(_string(v))
    elif isinstance(v, list):
        out.append("[")
        for i, x in enumerate(v):
            if i:
                out.append(",")
            _write(x, out)
        out.append("]")
    elif isinstance(v, Repeated):
        raise JCSError("an object repeats a key")
    elif isinstance(v, dict):
        out.append("{")
        for i, k in enumerate(sorted(v, key=lambda key: key.encode("utf-16-be"))):
            if i:
                out.append(",")
            out.append(_string(k))
            out.append(":")
            _write(v[k], out)
        out.append("}")
    else:
        raise JCSError("not a JSON value: %r" % (v,))


def canonical(v):
    """The canonical bytes of a parsed value; JCSError for one that has none, such as an object that repeats a key."""
    out = []
    _write(v, out)
    return "".join(out).encode("utf-8")


def transform(data):
    """The canonical form of a JSON text."""
    return canonical(parse(data))
