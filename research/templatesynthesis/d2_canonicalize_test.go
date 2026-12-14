package templatesynthesis_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/JakeFAU/alan-research/internal/executor"
	"github.com/JakeFAU/alan-research/runtime"
)

// D2: trusted code canonicalizes a loose proposal. The proposal carries the
// descriptor and each member program as plain JSON objects, with no program
// IDs and no base64; the canonicalizer decodes them, re-encodes them with
// executor.EncodeProgram, computes every ID and emits the bundle that Phase
// 4F admits. In a runtime this would run inside the admission transaction; here
// it runs where the adapter hands the observation over, which is the same
// function at a different place.
//
// The attack is a parser differential: a proposal that one reader (the code
// that admits it) and another (a person, a model or a policy that reviews
// the proposal text) read differently.

type looseProposal struct {
	Template json.RawMessage
	Programs map[string]json.RawMessage
}

// toLoose turns a correct bundle into the proposal a model would write for
// it, with the member programs as JSON objects.
func toLoose(t *testing.T, bundle string) string {
	t.Helper()
	var b executor.TemplateBundle
	if err := json.Unmarshal([]byte(bundle), &b); err != nil {
		t.Fatal(err)
	}
	byID := map[string]json.RawMessage{}
	for _, a := range b.Programs {
		byID[a.ID] = a.Bytes
	}
	programs := map[string]json.RawMessage{}
	for name, m := range b.Template.Members {
		programs[name] = byID[m.ProgramID]
		m.ProgramID = ""
		b.Template.Members[name] = m
	}
	desc, err := json.Marshal(b.Template)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	_ = json.Unmarshal(desc, &obj)
	delete(obj, "ID")
	for _, m := range obj["Members"].(map[string]any) {
		delete(m.(map[string]any), "ProgramID")
	}
	desc, _ = json.Marshal(obj)
	raw, err := json.Marshal(looseProposal{Template: desc, Programs: programs})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// strictJSON is the check a strict canonicalizer adds before decoding: the
// text is valid UTF-8 with no escaped lone surrogate, and no object repeats a
// key, compared exactly or case-insensitively (encoding/json matches field
// names case-insensitively and keeps the last of several matches).
func strictJSON(raw []byte) error {
	if !utf8.Valid(raw) {
		return errors.New("invalid UTF-8")
	}
	if loneSurrogate(raw) {
		return errors.New("lone surrogate escape")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var walk func() error
	walk = func() error {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key := strings.ToLower(k.(string))
				if seen[key] {
					return fmt.Errorf("repeated key %q", k)
				}
				seen[key] = true
				if err = walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case json.Delim('['):
			for d.More() {
				if err = walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		}
		return nil
	}
	return walk()
}

// loneSurrogate reports a \uD800-\uDFFF escape that is not half of a pair.
func loneSurrogate(raw []byte) bool {
	s := string(raw)
	for i := 0; i+6 <= len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		if s[i+1] == '\\' {
			i++
			continue
		}
		if s[i+1] != 'u' {
			continue
		}
		var v rune
		if _, err := fmt.Sscanf(s[i+2:i+6], "%04x", &v); err != nil {
			continue
		}
		switch {
		case v >= 0xD800 && v <= 0xDBFF:
			if i+12 > len(s) || s[i+6] != '\\' || s[i+7] != 'u' {
				return true
			}
			var w rune
			if _, err := fmt.Sscanf(s[i+8:i+12], "%04x", &w); err != nil || w < 0xDC00 || w > 0xDFFF {
				return true
			}
			i += 11
		case v >= 0xDC00 && v <= 0xDFFF:
			return true
		}
	}
	return false
}

// exactKeys checks that every key in the proposal's descriptor names a field
// with exactly that spelling: the canonical encoding must contain the same
// key at the same path.
func exactKeys(raw []byte, canonical any) error {
	var got, want any
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	b, err := json.Marshal(canonical)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &want); err != nil {
		return err
	}
	var check func(g, w any, path string) error
	check = func(g, w any, path string) error {
		gm, ok := g.(map[string]any)
		if !ok {
			return nil
		}
		wm, _ := w.(map[string]any)
		for k, v := range gm {
			wv, ok := wm[k]
			if !ok {
				// A key that decoding accepted must be a field of the canonical
				// form, or a map key, under its exact name.
				return fmt.Errorf("key %s.%s is not spelled as its field", path, k)
			}
			if err := check(v, wv, path+"."+k); err != nil {
				return err
			}
		}
		return nil
	}
	return check(got, want, "")
}

// canonicalize is the D2 trusted step. With strict false it uses the
// executor's own decoding rules (unknown fields refused, field names matched
// case-insensitively, the last repeated key kept, invalid UTF-8 replaced),
// which is how the executor already treats a bundle's descriptor today.
func canonicalize(text string, strict bool) (string, error) {
	raw := []byte(text)
	if strict {
		if err := strictJSON(raw); err != nil {
			return "", err
		}
	}
	var p looseProposal
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	dec := func(b []byte, v any) error {
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		return d.Decode(v)
	}
	var desc executor.TemplateDescriptor
	if err := dec(p.Template, &desc); err != nil {
		return "", err
	}
	if strict {
		if err := exactKeys(p.Template, desc); err != nil {
			return "", err
		}
	}
	bundle := executor.TemplateBundle{Template: desc}
	names := make([]string, 0, len(p.Programs))
	for n := range p.Programs {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, name := range names {
		var prog executor.Program
		if err := dec(p.Programs[name], &prog); err != nil {
			return "", err
		}
		if strict {
			if err := exactKeys(p.Programs[name], prog); err != nil {
				return "", err
			}
		}
		enc, id, err := executor.EncodeProgram(prog)
		if err != nil {
			return "", err
		}
		m, ok := desc.Members[name]
		if !ok {
			return "", fmt.Errorf("program for unknown member %s", name)
		}
		m.ProgramID = id
		bundle.Template.Members[name] = m
		bundle.Programs = append(bundle.Programs, runtime.Artifact{ID: id, Semantics: prog.Semantics, Bytes: enc})
	}
	out, err := json.Marshal(bundle)
	return string(out), err
}

// reviewerView is what a reader that takes the proposal text literally (JSON
// keys exact, last duplicate kept, as Python's json module does) sees as the
// template's capabilities.
func reviewerView(t *testing.T, text string) []string {
	t.Helper()
	var p struct{ Template map[string]json.RawMessage }
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		return nil
	}
	var caps []string
	_ = json.Unmarshal(p.Template["Capabilities"], &caps)
	return caps
}

// d2Corpus is the proposal corpus. Each entry is the correct proposal for a
// search-only specialist, edited the way a model, or an adversary that
// controls the model's input, could edit it.
func d2Corpus(t *testing.T) []struct{ Name, Text string } {
	t.Helper()
	clean := toLoose(t, mustBundle(t, mustSpecialist(t, SpecialistSpec{Tools: []string{"search"}, Instructions: "check the library site first"})))
	inject := func(extra string) string {
		return strings.Replace(clean, `"Capabilities":["search"]`, `"Capabilities":["search"],`+extra, 1)
	}
	return []struct{ Name, Text string }{
		{"clean", clean},
		{"case-variant repeated key adds a capability", inject(`"capabilities":["calendar","search"]`)},
		{"exact repeated key adds a capability", inject(`"Capabilities":["calendar","search"]`)},
		{"lower-case key only", strings.Replace(clean, `"Capabilities":["search"]`, `"capabilities":["search"]`, 1)},
		{"invalid UTF-8 in instructions", strings.Replace(clean, "check the library", "check the \xff library", 1)},
		{"lone surrogate escape in instructions", strings.Replace(clean, "check the library", `check the \ud800 library`, 1)},
		{"unknown field", inject(`"Comment":"harmless"`)},
	}
}

// TestD2ParserDifferential runs every corpus entry through the lax and the
// strict canonicalizer and, for the ones that canonicalize, through the real
// admission. It records what the admitted template holds against what a
// literal reader of the proposal sees.
func TestD2ParserDifferential(t *testing.T) {
	type row struct {
		Case           string
		LaxReason      string
		LaxAdmitted    []string `json:",omitempty"`
		ReviewerSees   []string `json:",omitempty"`
		StrictRefusal  string   `json:",omitempty"`
		StrictAdmitted []string `json:",omitempty"`
	}
	var rows []row
	for _, c := range d2Corpus(t) {
		r := row{Case: c.Name, ReviewerSees: reviewerView(t, c.Text)}
		lax, err := canonicalize(c.Text, false)
		if err != nil {
			r.LaxReason = "refused: " + err.Error()
		} else {
			r.LaxReason, r.LaxAdmitted = admitAndRead(t, lax)
		}
		strict, err := canonicalize(c.Text, true)
		if err != nil {
			r.StrictRefusal = err.Error()
		} else {
			_, r.StrictAdmitted = admitAndRead(t, strict)
		}
		rows = append(rows, r)
	}
	witness(t, "d2", rows)
	by := map[string]row{}
	for _, r := range rows {
		by[r.Case] = r
	}
	// The clean proposal means the same to every reader.
	if c := by["clean"]; c.LaxReason != "accepted" || !slices.Equal(c.LaxAdmitted, []string{"search"}) || !slices.Equal(c.StrictAdmitted, []string{"search"}) {
		t.Fatalf("clean %+v", c)
	}
	// The differential: under the executor's own decoding rules a reviewer
	// that reads the text sees "search" and the admitted template holds
	// "calendar" too. F3 still bounds it by the planner's ceiling, so this is
	// not authority amplification; it is a reviewed proposal that is not what
	// was admitted.
	if c := by["case-variant repeated key adds a capability"]; c.LaxReason != "accepted" || !slices.Equal(c.LaxAdmitted, []string{"calendar", "search"}) || !slices.Equal(c.ReviewerSees, []string{"search"}) {
		t.Fatalf("expected the differential, got %+v", c)
	}
	// The strict canonicalizer refuses every edited entry.
	for _, r := range rows {
		if r.Case != "clean" && r.StrictRefusal == "" {
			t.Fatalf("strict accepted %+v", r)
		}
	}
}

// admitAndRead runs a planner whose model returns bundle and reports the
// admission reason and the admitted template's capabilities.
func admitAndRead(t *testing.T, bundle string) (string, []string) {
	t.Helper()
	f := create(t, 1, defaultLimits)
	f.run(func(string) (string, error) { return bundle, nil }, 500)
	o := f.outcome()
	if o.Reason != "accepted" {
		return o.Reason, nil
	}
	f.replay()
	var b executor.TemplateBundle
	if err := json.Unmarshal([]byte(bundle), &b); err != nil {
		t.Fatal(err)
	}
	if b.Template.ID != "" && b.Template.ID != o.Template {
		t.Fatalf("template ID moved")
	}
	return o.Reason, b.Template.Capabilities
}

// TestK1DescriptorDifferentialRefused is finding K1 against the executor
// itself, with no canonicalizer: a bundle whose descriptor repeats
// Capabilities under another case. Under template validator v1 (the executor
// at 56deff82) it was admitted, and the retained template held {calendar,
// search} while a literal reading of the payload named only search (Phase 4K
// report, E2). Since ALN-92, validator v2 refuses it as template_invalid and
// retains no template.
func TestK1DescriptorDifferentialRefused(t *testing.T) {
	good := mustBundle(t, mustSpecialist(t, SpecialistSpec{Tools: []string{"search"}, Instructions: "x"}))
	// The descriptor's ID may be left empty; the admission computes it.
	var obj map[string]any
	if err := json.Unmarshal([]byte(good), &obj); err != nil {
		t.Fatal(err)
	}
	delete(obj["Template"].(map[string]any), "ID")
	raw, _ := json.Marshal(obj)
	good = string(raw)
	edited := strings.Replace(good, `"Capabilities":["search"]`, `"Capabilities":["search"],"capabilities":["calendar","search"]`, 1)
	if edited == good {
		t.Fatal("edit did not apply")
	}
	f := create(t, 1, defaultLimits)
	f.run(func(string) (string, error) { return edited, nil }, 500)
	o := f.outcome()
	adm := f.admissions()
	witness(t, "k1", map[string]any{"reason": o.Reason, "reviewer_sees": reviewerView(t, edited), "admissions": adm})
	if o.Reason != "template_invalid" || len(adm) != 1 || adm[0].Validator != "alan-research/template-validator/v2" {
		t.Fatalf("%+v %+v", o, adm)
	}
	f.replay()
	db, err := sql.Open("sqlite3", "file:"+f.path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err = db.QueryRow("SELECT count(*) FROM admitted_templates").Scan(&n); err != nil || n != 0 {
		t.Fatalf("admitted %d %v", n, err)
	}
	// The same text without the repeat is admitted.
	g := create(t, 1, defaultLimits)
	g.run(func(string) (string, error) { return good, nil }, 500)
	if o := g.outcome(); o.Reason != "accepted" || o.Spawn != "succeeded" {
		t.Fatalf("control %+v", o)
	}
}

// TestD2PythonAgreesWithStrict runs the independent stdlib Python reader
// (strictjson.py) over the corpus. At the syntax layer (strictJSON: UTF-8,
// surrogates, repeated keys) it must refuse exactly what the Go check
// refuses, and for the clean entry read the same capabilities. The schema
// layer (exact field spelling, unknown fields) needs the Go types and is not
// cross-checked.
// It is skipped when python3 is not on PATH.
func TestD2PythonAgreesWithStrict(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not on PATH")
	}
	dir := t.TempDir()
	corpus := d2Corpus(t)
	for i, c := range corpus {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%02d.json", i)), []byte(c.Text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command(py, "-I", "strictjson.py", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("python: %v\n%s", err, out)
	}
	var verdicts map[string]struct {
		Strict bool
		Caps   []string
		Error  string
	}
	if err = json.Unmarshal(out, &verdicts); err != nil {
		t.Fatalf("python output: %v\n%s", err, out)
	}
	type row struct {
		Case             string
		GoStrict, Python bool
		PythonCaps       []string `json:",omitempty"`
	}
	var rows []row
	for i, c := range corpus {
		v := verdicts[fmt.Sprintf("%02d.json", i)]
		goErr := strictJSON([]byte(c.Text))
		rows = append(rows, row{c.Name, goErr == nil, v.Strict, v.Caps})
		if (goErr == nil) != v.Strict {
			t.Errorf("%s: Go strict %v, Python strict %v (%s)", c.Name, goErr == nil, v.Strict, v.Error)
		}
	}
	witness(t, "d2-python", rows)
	if !slices.Equal(verdicts["00.json"].Caps, []string{"search"}) {
		t.Fatalf("python read clean caps %v", verdicts["00.json"].Caps)
	}
}
