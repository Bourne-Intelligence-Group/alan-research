"""Independent strict reader for Phase 4K D2 proposals (stdlib only).

Reads every *.json file in the directory given as the only argument and
prints one JSON object mapping file name to a verdict:

  Strict  true when the text is valid UTF-8, has no lone surrogate, and no
          object repeats a key exactly or case-insensitively
  Caps    the template's "Capabilities" as a literal reader sees them
          (exact key, last duplicate kept, Python's default)
  Error   why a strict read refused the text

It shares no code with the Go canonicalizer in d2_canonicalize_test.go.
"""

import json
import os
import sys


class Refused(Exception):
    pass


def no_repeats(pairs):
    seen = set()
    for key, _ in pairs:
        folded = key.casefold()
        if folded in seen:
            raise Refused("repeated key %r" % key)
        seen.add(folded)
    return dict(pairs)


def has_lone_surrogate(value):
    if isinstance(value, str):
        return any(0xD800 <= ord(ch) <= 0xDFFF for ch in value)
    if isinstance(value, dict):
        return any(has_lone_surrogate(k) or has_lone_surrogate(v) for k, v in value.items())
    if isinstance(value, list):
        return any(has_lone_surrogate(v) for v in value)
    return False


def verdict(raw):
    out = {"Strict": False, "Caps": None, "Error": ""}
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError as err:
        out["Error"] = "invalid UTF-8: %s" % err
        try:
            text = raw.decode("utf-8", errors="replace")
        except Exception:  # pragma: no cover
            return out
    else:
        text_ok = True
    try:
        literal = json.loads(text)
        caps = literal.get("Template", {}).get("Capabilities")
        out["Caps"] = caps
    except ValueError as err:
        out["Error"] = out["Error"] or str(err)
        return out
    if out["Error"]:
        return out
    try:
        strict = json.loads(text, object_pairs_hook=no_repeats)
    except (Refused, ValueError) as err:
        out["Error"] = str(err)
        return out
    if has_lone_surrogate(strict):
        out["Error"] = "lone surrogate"
        return out
    out["Strict"] = text_ok
    return out


def main():
    directory = sys.argv[1]
    result = {}
    for name in sorted(os.listdir(directory)):
        if name.endswith(".json"):
            with open(os.path.join(directory, name), "rb") as handle:
                result[name] = verdict(handle.read())
    json.dump(result, sys.stdout, sort_keys=True)


if __name__ == "__main__":
    main()
