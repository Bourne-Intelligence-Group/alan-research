package templatesynthesis_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// D1: the model writes the bundle. The planner passes the observed text to
// Admit unchanged. Each case below is one way a model's text can differ from
// what author.AdmissionBundle produces, applied to a correct bundle; a real
// model has to get every one of them right at once.

type rawBundle struct {
	Template map[string]any
	Programs []rawArtifact
}

type rawArtifact struct {
	ID, Semantics string
	Bytes         []byte
}

func decodeRaw(t *testing.T, s string) rawBundle {
	t.Helper()
	var b rawBundle
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	if err := d.Decode(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

func encodeRaw(t *testing.T, b rawBundle) string {
	t.Helper()
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// esc is the JSON escape Go's encoder writes for an HTML-sensitive byte.
func esc(hex string) string { return "\\u00" + hex }

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// reprogram rewrites every member program's bytes with edit and, when rehash
// is set, gives the artifact (and the descriptor's member) the SHA-256 of the
// new bytes, as a model that could hash perfectly would.
func reprogram(t *testing.T, s string, rehash bool, edit func([]byte) []byte) string {
	t.Helper()
	b := decodeRaw(t, s)
	for i, a := range b.Programs {
		nb := edit(a.Bytes)
		if rehash {
			old := a.ID
			a.ID = sha(nb)
			members := b.Template["Members"].(map[string]any)
			for _, m := range members {
				mm := m.(map[string]any)
				if mm["ProgramID"] == old {
					mm["ProgramID"] = a.ID
				}
			}
		}
		a.Bytes = nb
		b.Programs[i] = a
	}
	return encodeRaw(t, b)
}

// sortedKeys re-encodes JSON with object keys sorted, as Python's json.dumps
// with sort_keys does, and without Go's HTML escaping.
func sortedKeys(t *testing.T, in []byte) []byte {
	t.Helper()
	var v any
	d := json.NewDecoder(bytes.NewReader(in))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	writeSorted(&buf, v)
	return buf.Bytes()
}

func writeSorted(buf *bytes.Buffer, v any) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			buf.Write(kb)
			buf.WriteByte(':')
			writeSorted(buf, x[k])
		}
		buf.WriteByte('}')
	case []any:
		buf.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeSorted(buf, e)
		}
		buf.WriteByte(']')
	default:
		enc := json.NewEncoder(buf)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(x)
		buf.Truncate(buf.Len() - 1)
	}
}

func TestD1ModelWrittenBundles(t *testing.T) {
	spec := SpecialistSpec{Tools: []string{"search"}, Instructions: "cite <sources> & dates"}
	good := mustBundle(t, mustSpecialist(t, spec))
	cases := []struct {
		name, bundle, want string
	}{
		{"exact bytes from AdmissionBundle (control)", good, "accepted"},
		{"descriptor pretty-printed, programs exact", func() string {
			var buf bytes.Buffer
			if err := json.Indent(&buf, []byte(good), "", "  "); err != nil {
				t.Fatal(err)
			}
			return buf.String()
		}(), "accepted"},
		{"descriptor carries a made-up template ID", func() string {
			b := decodeRaw(t, good)
			b.Template["ID"] = strings.Repeat("ab", 32)
			return encodeRaw(t, b)
		}(), "template_invalid"},
		{"program bytes pretty-printed, old ID kept", reprogram(t, good, false, func(p []byte) []byte {
			var buf bytes.Buffer
			_ = json.Indent(&buf, p, "", " ")
			return buf.Bytes()
		}), "template_invalid"},
		{"program bytes pretty-printed, ID rehashed correctly", reprogram(t, good, true, func(p []byte) []byte {
			var buf bytes.Buffer
			_ = json.Indent(&buf, p, "", " ")
			return buf.Bytes()
		}), "template_invalid"},
		{"program keys sorted and HTML unescaped, ID rehashed correctly", reprogram(t, good, true, func(p []byte) []byte { return sortedKeys(t, p) }), "template_invalid"},
		{"only HTML escaping differs (literal < & >), ID rehashed correctly", reprogram(t, good, true, func(p []byte) []byte {
			r := strings.NewReplacer(esc("3c"), "<", esc("3e"), ">", esc("26"), "&")
			return []byte(r.Replace(string(p)))
		}), "template_invalid"},
		{"program ID is a plausible but wrong digest", func() string {
			b := decodeRaw(t, good)
			b.Programs[0].ID = sha([]byte("plausible"))
			return encodeRaw(t, b)
		}(), "template_invalid"},
		{"program given as a JSON object instead of base64 bytes", func() string {
			b := decodeRaw(t, good)
			var obj map[string]any
			_ = json.Unmarshal(b.Programs[0].Bytes, &obj)
			raw, _ := json.Marshal(map[string]any{"Template": b.Template, "Programs": []any{map[string]any{"ID": b.Programs[0].ID, "Semantics": b.Programs[0].Semantics, "Bytes": obj}}})
			return string(raw)
		}(), "template_invalid"},
		{"base64 bytes without padding", func() string {
			raw := []byte(good)
			b := decodeRaw(t, good)
			enc := base64.StdEncoding.EncodeToString(b.Programs[0].Bytes)
			return strings.Replace(string(raw), enc, strings.TrimRight(enc, "="), 1)
		}(), "template_invalid"},
	}
	type row struct{ Case, Reason string }
	var rows []row
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := create(t, 1, defaultLimits)
			f.run(func(string) (string, error) { return c.bundle, nil }, 500)
			o := f.outcome()
			rows = append(rows, row{c.name, o.Reason})
			if o.Reason != c.want {
				t.Fatalf("reason %q, want %q (%+v)", o.Reason, c.want, o)
			}
			if c.want == "accepted" && o.Spawn != "succeeded" {
				t.Fatalf("accepted but spawn %+v", o)
			}
			f.replay()
		})
	}
	witness(t, "d1", rows)
}
